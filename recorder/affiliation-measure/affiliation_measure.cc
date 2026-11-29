// affiliation_measure: a temporary, measuring-only trunk-recorder plugin.
//
// Question it answers: on a patched call, how often could we tell which
// talkgroup the speaking radio is affiliated to? Radios announce their group
// affiliation (TSBK 0x28) only now and then: at power-on, when the knob
// changes, when they roam. This plugin keeps its own unit -> (talkgroup,
// time) map from those messages, and at call_end classifies each
// transmission's source unit against it. It writes counts only, never unit
// IDs, as one JSON line per interval (an hour by default) and once more when
// trunk-recorder stops.
//
// It is loaded beside the real plugins and changes nothing they do. Every
// callback catches everything and returns 0, does a few map operations under
// one mutex, and the only I/O is one small append per interval.
//
// Config (all optional):
//   "outputDir":       directory for affiliation-measure.jsonl
//                      (default /app/affiliation-measure; created if missing)
//   "intervalSeconds": how often to write a line (default 3600, aligned to
//                      the wall clock)
//   "maxUnits":        cap on the unit map per system (default 200000)

#include <plugin_manager/plugin_api.h>

#include <boost/dll/alias.hpp>
#include <boost/log/trivial.hpp>

#include <sys/stat.h>
#include <sys/types.h>

#include <algorithm>
#include <array>
#include <cerrno>
#include <cmath>
#include <cstdint>
#include <cstdio>
#include <cstring>
#include <ctime>
#include <map>
#include <mutex>
#include <set>
#include <string>
#include <unordered_map>
#include <unordered_set>
#include <utility>
#include <vector>

#ifndef AFFILIATION_MEASURE_VERSION
#define AFFILIATION_MEASURE_VERSION "dev"
#endif

namespace {

const char *const kLog = "affiliation_measure: ";

// How a transmission's source unit relates to the call, as of the
// transmission's start.
enum Cls {
  kUnit0,            // no source unit on the transmission
  kUnknown,          // never heard from the unit since the plugin started
  kRegisteredOnly,   // heard a registration, never a talkgroup
  kAffiliatedLater,  // its only talkgroup arrived after this transmission began
  kRecordedTg,       // unpatched call: affiliated to the call's talkgroup
  kOtherTg,          // unpatched call: affiliated to some other talkgroup
  kPatchMember,      // patched call: affiliated to a member of the patch (a side)
  kPatchSupergroup,  // patched call: affiliated to the patch's supergroup
  kOutsidePatch,     // patched call: affiliated to a talkgroup not in the patch
  kNCls
};
const char *const kClsName[kNCls] = {"unit0",      "unknown",   "registered_only",  "affiliated_later", "recorded_tg",
                                     "other_tg",   "patch_member", "patch_supergroup", "outside_patch"};

enum Age { kLt1h, kLt24h, kOlder, kNAge };
const char *const kAgeName[kNAge] = {"lt1h", "lt24h", "older"};

enum Via { kViaAffiliation, kViaLocation, kNVia };
const char *const kViaName[kNVia] = {"affiliation", "location"};

constexpr size_t kMaxSpeakers = 50000;      // per window
constexpr size_t kMaxDistinct = 100000;     // distinct-unit sets per window
constexpr size_t kMaxTalkgroups = 2000;     // per-talkgroup breakdown
constexpr size_t kMaxSupergroups = 10000;
constexpr int64_t kSlackS = 2;              // affiliation this close before key-up counts

struct Entry {
  long tg = 0;  // 0: no talkgroup heard yet (registration only)
  int64_t t = 0;
  uint8_t via = kViaAffiliation;
  long prev_tg = 0;  // the one before, for transmissions that began before tg arrived
  int64_t prev_t = 0;
  uint8_t prev_via = kViaAffiliation;
  int64_t registered = 0;
};

struct Tally {
  uint64_t calls = 0;
  std::array<uint64_t, kNCls> tx{};
  std::array<double, kNCls> secs{};
  std::array<uint64_t, kNAge> age{};  // over transmissions with a known talkgroup
  std::array<uint64_t, kNVia> via{};

  json to_json(bool detail) const {
    json j;
    j["calls"] = calls;
    json t = json::object(), s = json::object();
    for (int c = 0; c < kNCls; c++) {
      if (tx[c]) {
        t[kClsName[c]] = tx[c];
        if (detail) s[kClsName[c]] = std::round(secs[c] * 10) / 10;
      }
    }
    j["tx"] = t;
    if (detail) {
      j["seconds"] = s;
      json a = json::object(), v = json::object();
      for (int i = 0; i < kNAge; i++) a[kAgeName[i]] = age[i];
      for (int i = 0; i < kNVia; i++) v[kViaName[i]] = via[i];
      j["known_age"] = a;
      j["known_via"] = v;
    }
    return j;
  }
};

struct Window {
  int64_t from = 0;
  uint64_t trunk_messages = 0;
  uint64_t affiliations = 0, affiliations_tg0 = 0, affiliations_same_as_before = 0, affiliations_changed = 0,
           affiliations_to_patched_tg = 0;
  uint64_t locations = 0, registrations = 0, deregistrations = 0;
  uint64_t unknown_op28 = 0;  // parsed as UNKNOWN with opcode 0x28: the MBT group affiliation response trunk-recorder drops
  uint64_t unknown_op2a = 0;  // group affiliation query (only logged by trunk-recorder)
  uint64_t patch_adds = 0;
  uint64_t map_full_drops = 0;
  uint64_t patched_calls_on_supergroup = 0;
  std::unordered_set<long> affiliating_units;  // only to count them
  std::unordered_set<long> unpatched_speakers;
  Tally patched, unpatched;
  std::map<long, Tally> by_tg;              // patched calls, by recorded talkgroup
  std::map<long, std::vector<long>> members;  // recorded talkgroup -> last patch seen
  std::unordered_map<long, std::array<uint64_t, kNCls>> speakers;  // patched calls only
  uint64_t speakers_dropped = 0;

  void reset(int64_t now) {
    *this = Window();
    from = now;
  }
};

struct SysState {
  std::string name;
  std::unordered_map<long, Entry> units;
  std::unordered_set<long> supergroups;
  Window hour, total;
};

int64_t now_s() { return int64_t(std::time(nullptr)); }

std::string iso(int64_t t) {
  char buf[32];
  std::time_t tt = std::time_t(t);
  std::tm tm{};
  gmtime_r(&tt, &tm);
  std::strftime(buf, sizeof buf, "%Y-%m-%dT%H:%M:%SZ", &tm);
  return buf;
}

json speakers_json(const Window &w) {
  std::vector<std::pair<uint64_t, const std::array<uint64_t, kNCls> *>> v;
  v.reserve(w.speakers.size());
  uint64_t total = 0, with_member = 0;
  for (const auto &kv : w.speakers) {
    uint64_t n = 0;
    for (uint64_t c : kv.second) n += c;
    total += n;
    if (kv.second[kPatchMember]) with_member++;
    v.emplace_back(n, &kv.second);
  }
  std::sort(v.begin(), v.end(), [](const auto &a, const auto &b) { return a.first > b.first; });
  std::array<uint64_t, kNCls> top5{}, rest{};
  uint64_t top5_tx = 0, top10_tx = 0;
  for (size_t i = 0; i < v.size(); i++) {
    if (i < 10) top10_tx += v[i].first;
    if (i < 5) top5_tx += v[i].first;
    auto &dst = i < 5 ? top5 : rest;
    for (int c = 0; c < kNCls; c++) dst[c] += (*v[i].second)[c];
  }
  auto cls = [](const std::array<uint64_t, kNCls> &a) {
    json j = json::object();
    for (int c = 0; c < kNCls; c++)
      if (a[c]) j[kClsName[c]] = a[c];
    return j;
  };
  return {{"distinct", w.speakers.size()},   {"tx", total},          {"top5_tx", top5_tx},
          {"top10_tx", top10_tx},            {"top5", cls(top5)},    {"rest", cls(rest)},
          {"distinct_with_patch_member", with_member}, {"dropped_tx", w.speakers_dropped}};
}

json window_json(const SysState &s, const Window &w, int64_t to) {
  json by_tg = json::object();
  for (const auto &kv : w.by_tg) {
    json j = kv.second.to_json(false);
    auto m = w.members.find(kv.first);
    if (m != w.members.end()) j["patch"] = m->second;
    j["supergroup"] = s.supergroups.count(kv.first) > 0;
    by_tg[std::to_string(kv.first)] = j;
  }
  return {
      {"from", iso(w.from)},
      {"to", iso(to)},
      {"seconds", to - w.from},
      {"trunk_messages", w.trunk_messages},
      {"affiliations", w.affiliations},
      {"affiliations_tg0", w.affiliations_tg0},
      {"affiliations_same_as_before", w.affiliations_same_as_before},
      {"affiliations_changed", w.affiliations_changed},
      {"affiliations_to_patched_tg", w.affiliations_to_patched_tg},
      {"affiliating_units", w.affiliating_units.size()},
      {"locations", w.locations},
      {"registrations", w.registrations},
      {"deregistrations", w.deregistrations},
      {"unknown_op28", w.unknown_op28},
      {"unknown_op2a", w.unknown_op2a},
      {"patch_adds", w.patch_adds},
      {"map_full_drops", w.map_full_drops},
      {"patched", w.patched.to_json(true)},
      {"patched_calls_on_supergroup", w.patched_calls_on_supergroup},
      {"patched_speakers", speakers_json(w)},
      {"unpatched", w.unpatched.to_json(true)},
      {"unpatched_speakers", w.unpatched_speakers.size()},
      {"patched_by_tg", by_tg},
  };
}

class AffiliationMeasure : public Plugin_Api {
 public:
  int parse_config(json config_data) override {
    try {
      if (config_data.contains("outputDir") && config_data["outputDir"].is_string())
        dir_ = config_data["outputDir"].get<std::string>();
      while (dir_.size() > 1 && dir_.back() == '/') dir_.pop_back();
      long iv = config_data.value("intervalSeconds", 3600L);
      interval_ = iv < 1 ? 3600 : iv;
      long mu = config_data.value("maxUnits", 200000L);
      max_units_ = mu < 1 ? 200000 : size_t(mu);
    } catch (...) {
      BOOST_LOG_TRIVIAL(error) << kLog << "bad config; using defaults";
    }
    return 0;
  }

  int init(Config *config, std::vector<Source *> sources, std::vector<System *> systems) override {
    try {
      // Plugin_Api::init only sets frequency_format, which this plugin doesn't
      // use (and which, as a global in trunk-recorder, --no-undefined rejects).
      std::lock_guard<std::mutex> lock(mu_);
      for (System *s : systems)
        if (s) sys_state(s->get_sys_num(), s->get_short_name());
    } catch (...) {
    }
    return 0;
  }

  int start() override {
    try {
      if (mkdir(dir_.c_str(), 0755) != 0 && errno != EEXIST) {
        BOOST_LOG_TRIVIAL(error) << kLog << "can't create " << dir_ << ": " << std::strerror(errno);
      }
      path_ = dir_ + "/affiliation-measure.jsonl";
      const int64_t now = now_s();
      std::string line;
      {
        std::lock_guard<std::mutex> lock(mu_);
        started_ = now;
        next_flush_ = (now / interval_ + 1) * interval_;
        for (auto &kv : systems_) {
          kv.second.hour.reset(now);
          kv.second.total.reset(now);
        }
        json names = json::array();
        for (auto &kv : systems_) names.push_back(kv.second.name);
        line = json({{"type", "start"}, {"at", iso(now)}, {"version", AFFILIATION_MEASURE_VERSION},
                     {"interval_s", interval_}, {"max_units", max_units_}, {"systems", names}})
                   .dump();
      }
      append(line);
      BOOST_LOG_TRIVIAL(info) << kLog << AFFILIATION_MEASURE_VERSION << " writing counts to " << path_ << " every "
                              << interval_ << " s";
    } catch (...) {
    }
    return 0;
  }

  int stop() override {
    try {
      flush(now_s(), true);
    } catch (...) {
    }
    return 0;
  }

  // Main thread, every few seconds.
  int system_rates(std::vector<System *> systems, float timeDiff) override {
    try {
      maybe_flush();
    } catch (...) {
    }
    return 0;
  }

  // Main thread, every parsed control channel message.
  int trunk_message(std::vector<TrunkMessage> messages, System *system) override {
    try {
      if (!system) return 0;
      std::lock_guard<std::mutex> lock(mu_);
      SysState &s = sys_state(system->get_sys_num(), system->get_short_name());
      for (const TrunkMessage &m : messages) {
        each(s, [&](Window &w) { w.trunk_messages++; });
        if (m.message_type == PATCH_ADD) {
          each(s, [&](Window &w) { w.patch_adds++; });
          if (m.patch_data.sg && s.supergroups.size() < kMaxSupergroups) s.supergroups.insert(long(m.patch_data.sg));
        } else if (m.message_type == UNKNOWN && m.opcode == 0x28) {
          each(s, [&](Window &w) { w.unknown_op28++; });
        } else if (m.message_type == UNKNOWN && m.opcode == 0x2a) {
          each(s, [&](Window &w) { w.unknown_op2a++; });
        }
      }
    } catch (...) {
    }
    return 0;
  }

  int unit_group_affiliation(System *sys, long source_id, long talkgroup_num) override {
    try {
      if (!sys) return 0;
      bool patched = false;
      try {
        patched = talkgroup_num > 0 && sys->get_talkgroup_patch(talkgroup_num).size() > 1;
      } catch (...) {
      }
      std::lock_guard<std::mutex> lock(mu_);
      SysState &s = sys_state(sys->get_sys_num(), sys->get_short_name());
      each(s, [&](Window &w) {
        w.affiliations++;
        if (patched) w.affiliations_to_patched_tg++;
        if (w.affiliating_units.size() < kMaxDistinct) w.affiliating_units.insert(source_id);
      });
      if (talkgroup_num <= 0) {
        each(s, [&](Window &w) { w.affiliations_tg0++; });
        return 0;
      }
      learn(s, source_id, talkgroup_num, kViaAffiliation, true);
    } catch (...) {
    }
    return 0;
  }

  int unit_location(System *sys, long source_id, long talkgroup_num) override {
    try {
      if (!sys) return 0;
      std::lock_guard<std::mutex> lock(mu_);
      SysState &s = sys_state(sys->get_sys_num(), sys->get_short_name());
      each(s, [&](Window &w) { w.locations++; });
      if (talkgroup_num > 0) learn(s, source_id, talkgroup_num, kViaLocation, false);
    } catch (...) {
    }
    return 0;
  }

  int unit_registration(System *sys, long source_id) override {
    try {
      if (!sys || source_id <= 0) return 0;
      std::lock_guard<std::mutex> lock(mu_);
      SysState &s = sys_state(sys->get_sys_num(), sys->get_short_name());
      each(s, [&](Window &w) { w.registrations++; });
      Entry *e = entry(s, source_id);
      if (e) e->registered = now_s();
    } catch (...) {
    }
    return 0;
  }

  int unit_deregistration(System *sys, long source_id) override {
    try {
      if (!sys) return 0;
      std::lock_guard<std::mutex> lock(mu_);
      SysState &s = sys_state(sys->get_sys_num(), sys->get_short_name());
      each(s, [&](Window &w) { w.deregistrations++; });
      s.units.erase(source_id);  // the radio has left: what we knew is stale
    } catch (...) {
    }
    return 0;
  }

  // A call concluder worker thread.
  int call_end(Call_Data_t info) override {
    try {
      const std::vector<unsigned long> &patch = info.patched_talkgroups;
      const bool patched = patch.size() > 1;  // includes the call's own talkgroup
      std::lock_guard<std::mutex> lock(mu_);
      SysState &s = sys_state(info.sys_num, info.short_name);
      const bool on_sg = patched && s.supergroups.count(info.talkgroup) > 0;
      each(s, [&](Window &w) {
        Tally &t = patched ? w.patched : w.unpatched;
        t.calls++;
        if (patched) {
          if (on_sg) w.patched_calls_on_supergroup++;
          if (w.by_tg.size() < kMaxTalkgroups || w.by_tg.count(info.talkgroup)) {
            w.by_tg[info.talkgroup].calls++;
            std::vector<long> m(patch.begin(), patch.end());
            std::sort(m.begin(), m.end());
            w.members[info.talkgroup] = m;
          }
        }
      });
      for (const Transmission &tx : info.transmission_list) {
        int age = -1, via = -1;
        const Cls c = classify(s, info, patched, tx, &age, &via);
        each(s, [&](Window &w) {
          Tally &t = patched ? w.patched : w.unpatched;
          t.tx[c]++;
          t.secs[c] += tx.length > 0 ? tx.length : 0;
          if (age >= 0) t.age[age]++;
          if (via >= 0) t.via[via]++;
          if (patched) {
            auto it = w.by_tg.find(info.talkgroup);
            if (it != w.by_tg.end()) it->second.tx[c]++;
            if (tx.source > 0) {
              auto sp = w.speakers.find(tx.source);
              if (sp == w.speakers.end() && w.speakers.size() < kMaxSpeakers)
                sp = w.speakers.emplace(tx.source, std::array<uint64_t, kNCls>{}).first;
              if (sp != w.speakers.end())
                sp->second[c]++;
              else
                w.speakers_dropped++;
            }
          } else if (tx.source > 0 && w.unpatched_speakers.size() < kMaxDistinct) {
            w.unpatched_speakers.insert(tx.source);
          }
        });
      }
    } catch (...) {
    }
    try {
      maybe_flush();
    } catch (...) {
    }
    return 0;
  }

  static boost::shared_ptr<AffiliationMeasure> create() { return boost::shared_ptr<AffiliationMeasure>(new AffiliationMeasure()); }

 private:
  // Caller holds mu_.
  SysState &sys_state(int sys_num, const std::string &name) {
    auto it = systems_.find(sys_num);
    if (it == systems_.end()) {
      it = systems_.emplace(sys_num, SysState()).first;
      it->second.name = name;
      const int64_t now = started_ ? now_s() : 0;
      it->second.hour.reset(now);
      it->second.total.reset(started_ ? started_ : now);
    }
    return it->second;
  }

  template <typename F>
  static void each(SysState &s, F f) {
    f(s.hour);
    f(s.total);
  }

  Entry *entry(SysState &s, long unit) {
    auto it = s.units.find(unit);
    if (it != s.units.end()) return &it->second;
    if (s.units.size() >= max_units_) {
      each(s, [](Window &w) { w.map_full_drops++; });
      return nullptr;
    }
    return &s.units.emplace(unit, Entry()).first->second;
  }

  void learn(SysState &s, long unit, long tg, Via via, bool count_change) {
    if (unit <= 0) return;
    Entry *e = entry(s, unit);
    if (!e) return;
    if (count_change && e->tg) {
      if (e->tg == tg)
        each(s, [](Window &w) { w.affiliations_same_as_before++; });
      else
        each(s, [](Window &w) { w.affiliations_changed++; });
    }
    if (e->tg != tg) {
      e->prev_tg = e->tg;
      e->prev_t = e->t;
      e->prev_via = e->via;
    }
    e->tg = tg;
    e->t = now_s();
    e->via = uint8_t(via);
  }

  // Caller holds mu_.
  Cls classify(const SysState &s, const Call_Data_t &info, bool patched, const Transmission &tx, int *age, int *via) {
    if (tx.source <= 0) return kUnit0;
    auto it = s.units.find(tx.source);
    if (it == s.units.end()) return kUnknown;
    const Entry &e = it->second;
    const int64_t at = tx.start_time > 0 ? int64_t(tx.start_time) : int64_t(info.start_time);
    long tg = 0;
    int64_t t = 0;
    uint8_t v = 0;
    if (e.tg && e.t <= at + kSlackS) {
      tg = e.tg, t = e.t, v = e.via;
    } else if (e.prev_tg && e.prev_t <= at + kSlackS) {
      tg = e.prev_tg, t = e.prev_t, v = e.prev_via;
    } else if (e.tg) {
      return kAffiliatedLater;
    } else {
      return kRegisteredOnly;
    }
    const int64_t a = at - t;
    *age = a < 3600 ? kLt1h : a < 86400 ? kLt24h : kOlder;
    *via = v;
    if (!patched) return tg == info.talkgroup ? kRecordedTg : kOtherTg;
    bool in = false;
    for (unsigned long m : info.patched_talkgroups)
      if (long(m) == tg) in = true;
    if (!in) return kOutsidePatch;
    return s.supergroups.count(tg) ? kPatchSupergroup : kPatchMember;
  }

  void maybe_flush() {
    const int64_t now = now_s();
    {
      std::lock_guard<std::mutex> lock(mu_);
      if (!started_ || now < next_flush_) return;
    }
    flush(now, false);
  }

  void flush(int64_t now, bool final) {
    std::vector<std::string> lines;
    {
      std::lock_guard<std::mutex> lock(mu_);
      if (!started_) return;
      if (!final && now < next_flush_) return;  // another thread got here first
      next_flush_ = (now / interval_ + 1) * interval_;
      for (auto &kv : systems_) {
        SysState &s = kv.second;
        size_t with_tg = 0;
        for (const auto &u : s.units)
          if (u.second.tg) with_tg++;
        json j = {{"type", final ? "final" : "interval"},
                  {"system", s.name},
                  {"uptime_s", now - started_},
                  {"map_units", s.units.size()},
                  {"map_units_with_tg", with_tg},
                  {"supergroups_seen", s.supergroups.size()},
                  {"interval", window_json(s, s.hour, now)},
                  {"since_start", window_json(s, s.total, now)}};
        lines.push_back(j.dump());
        s.hour.reset(now);
      }
    }
    for (const std::string &l : lines) append(l);
  }

  void append(const std::string &line) {
    std::lock_guard<std::mutex> lock(file_mu_);
    FILE *f = std::fopen(path_.c_str(), "a");
    if (!f) {
      if (!open_failed_logged_) {
        BOOST_LOG_TRIVIAL(error) << kLog << "can't append to " << path_ << ": " << std::strerror(errno);
        open_failed_logged_ = true;
      }
      return;
    }
    std::fputs(line.c_str(), f);
    std::fputc('\n', f);
    std::fclose(f);
  }

  std::string dir_ = "/app/affiliation-measure";
  std::string path_ = "/app/affiliation-measure/affiliation-measure.jsonl";
  int64_t interval_ = 3600;
  size_t max_units_ = 200000;

  std::mutex mu_;
  int64_t started_ = 0;
  int64_t next_flush_ = 0;
  std::map<int, SysState> systems_;

  std::mutex file_mu_;
  bool open_failed_logged_ = false;
};

}  // namespace

BOOST_DLL_ALIAS(AffiliationMeasure::create, create_plugin)
