// The recorder's calls the plugin counts per system for the call-quality
// metrics (ADR 0069): calls it heard granted but couldn't record, and
// encrypted calls, each counted once. It reads the call and monitoring
// states the pinned release gives a call (state.h), as plain numbers, so
// recorder/plugin/quality_test.cc can test it with nothing but a compiler;
// radioarchive.cc checks at compile time that the numbers are the
// release's.
#ifndef RADIOARCHIVE_QUALITY_H
#define RADIOARCHIVE_QUALITY_H

#include <cstddef>
#include <cstdint>
#include <iterator>
#include <map>
#include <set>
#include <utility>

namespace radioarchive {

// State and MonitoringState, as state.h numbers them in the pinned release.
constexpr int kStateMonitoring = 0;
constexpr int kStateRecording = 1;
constexpr int kMonitoringUnspecified = 0;
constexpr int kMonitoringNoSource = 3;
constexpr int kMonitoringNoRecorder = 4;
constexpr int kMonitoringEncrypted = 5;

// Why a granted call wasn't recorded, for the ones that count as missed.
enum class Missed {
  kNone,        // recorded, or not recorded on purpose (an unknown, ignored, encrypted or duplicate talkgroup)
  kNoRecorder,  // no recorder was free (or the one picked failed to start)
  kPriority,    // recorders were free, but fewer than the talkgroup's priority asks for
  kNoSource,    // no source covers the call's frequency
};

// The name a heartbeat gives the reason.
inline const char *reason(Missed m) {
  switch (m) {
    case Missed::kNoRecorder: return "no_recorder";
    case Missed::kPriority: return "priority";
    case Missed::kNoSource: return "no_source";
    default: return "";
  }
}

// How the recorder left a call it was granted, from its state once the grant
// has been handled. A call the recorder couldn't find a free recorder for
// stays MONITORING with its monitoring state unset: start_recorder returns
// without setting one. Every call it chose not to record has a monitoring
// state of its own (UNKNOWN_TG, IGNORED_TG, ENCRYPTED, DUPLICATE,
// SUPERSEDED), and is not missed.
inline Missed missed(int state, int monitoring_state) {
  if (state != kStateMonitoring) return Missed::kNone;
  switch (monitoring_state) {
    case kMonitoringUnspecified: return Missed::kNoRecorder;
    case kMonitoringNoRecorder: return Missed::kPriority;
    case kMonitoringNoSource: return Missed::kNoSource;
    default: return Missed::kNone;
  }
}

// One system's counts since the plugin started.
struct SystemTally {
  uint64_t no_recorder = 0;
  uint64_t priority = 0;
  uint64_t no_source = 0;
  uint64_t encrypted = 0;
};

// CallTally counts each call the recorder holds once: missed by its reason,
// and encrypted. The plugin shows it every call the recorder lists, as
// often as it likes; a call is counted the first time it's seen missed, and
// the first time it's seen encrypted. sweep forgets calls the recorder no
// longer holds: call numbers only go up, so a forgotten call never comes
// back.
class CallTally {
 public:
  void observe(int sys_num, long call_num, int state, int monitoring_state, bool encrypted) {
    Seen &s = seen_[{sys_num, call_num}];
    SystemTally &t = systems_[sys_num];
    if (!s.missed) {
      switch (missed(state, monitoring_state)) {
        case Missed::kNoRecorder: t.no_recorder++; s.missed = true; break;
        case Missed::kPriority: t.priority++; s.missed = true; break;
        case Missed::kNoSource: t.no_source++; s.missed = true; break;
        default: break;
      }
    }
    if (encrypted && !s.encrypted) {
      t.encrypted++;
      s.encrypted = true;
    }
  }

  // Forgets every call not in listed.
  void sweep(const std::set<std::pair<int, long>> &listed) {
    for (auto it = seen_.begin(); it != seen_.end();) {
      it = listed.count(it->first) ? std::next(it) : seen_.erase(it);
    }
  }

  // A system's counts, all 0 for one with no calls yet.
  SystemTally system(int sys_num) const {
    auto it = systems_.find(sys_num);
    return it == systems_.end() ? SystemTally{} : it->second;
  }

  size_t held() const { return seen_.size(); }

 private:
  struct Seen {
    bool missed = false;
    bool encrypted = false;
  };
  std::map<std::pair<int, long>, Seen> seen_;
  std::map<int, SystemTally> systems_;
};

}  // namespace radioarchive

#endif
