// Tests quality.h: which calls the plugin counts as missed and encrypted
// (ADR 0069), each once. The plugin CI test covers what the synthetic
// fixture can make (a call refused for its priority, an encrypted
// talkgroup); these cover the rest. recorder/plugin/Dockerfile builds and
// runs it before the plugin, so a failure fails the image build:
//
//   g++ -std=c++17 -o quality_test quality_test.cc && ./quality_test
#include "quality.h"

#include <cstdio>
#include <string>

using namespace radioarchive;

namespace {

int failures = 0;

void expect(const char *name, bool ok) {
  if (!ok) {
    std::printf("FAIL %s\n", name);
    failures++;
  } else {
    std::printf("ok   %s\n", name);
  }
}

bool same(SystemTally a, SystemTally b) {
  return a.no_recorder == b.no_recorder && a.priority == b.priority && a.no_source == b.no_source &&
         a.encrypted == b.encrypted;
}

// The other monitoring states, as state.h numbers them.
constexpr int kUnknownTalkgroup = 1, kIgnoredTalkgroup = 2, kDuplicate = 6, kSuperseded = 7;

}  // namespace

int main() {
  // Which states are missed, and why.
  expect("recording isn't missed", missed(kStateRecording, kMonitoringUnspecified) == Missed::kNone);
  expect("no recorder free", missed(kStateMonitoring, kMonitoringUnspecified) == Missed::kNoRecorder);
  expect("priority over the free recorders", missed(kStateMonitoring, kMonitoringNoRecorder) == Missed::kPriority);
  expect("no source covers the frequency", missed(kStateMonitoring, kMonitoringNoSource) == Missed::kNoSource);
  for (int s : {kUnknownTalkgroup, kIgnoredTalkgroup, kMonitoringEncrypted, kDuplicate, kSuperseded}) {
    char name[64];
    std::snprintf(name, sizeof(name), "monitoring state %d isn't missed", s);
    expect(name, missed(kStateMonitoring, s) == Missed::kNone);
  }
  expect("reasons are the heartbeat's words",
         std::string(reason(Missed::kNoRecorder)) == "no_recorder" && std::string(reason(Missed::kPriority)) == "priority" &&
             std::string(reason(Missed::kNoSource)) == "no_source" && std::string(reason(Missed::kNone)).empty());

  // Each call once, however often the recorder lists it.
  CallTally t;
  t.observe(0, 10, kStateMonitoring, kMonitoringUnspecified, false);
  t.observe(0, 10, kStateMonitoring, kMonitoringUnspecified, false);
  t.observe(0, 11, kStateMonitoring, kMonitoringNoRecorder, false);
  t.observe(0, 12, kStateMonitoring, kMonitoringNoSource, false);
  t.observe(0, 13, kStateRecording, kMonitoringUnspecified, false);
  expect("missed calls counted once each", same(t.system(0), SystemTally{1, 1, 1, 0}));

  // Encrypted: once, whether recorded (monitorEncrypted) or not, and also
  // when the flag comes on after the call was first seen.
  t.observe(0, 20, kStateMonitoring, kMonitoringEncrypted, true);
  t.observe(0, 20, kStateMonitoring, kMonitoringEncrypted, true);
  t.observe(0, 21, kStateRecording, kMonitoringUnspecified, false);
  t.observe(0, 21, kStateRecording, kMonitoringUnspecified, true);
  expect("encrypted calls counted once each", t.system(0).encrypted == 2);
  // Missed and encrypted (monitorEncrypted on, no recorder free): both.
  t.observe(0, 22, kStateMonitoring, kMonitoringUnspecified, true);
  expect("missed and encrypted", same(t.system(0), SystemTally{2, 1, 1, 3}));

  // Systems apart.
  t.observe(1, 10, kStateMonitoring, kMonitoringUnspecified, false);
  expect("another system's call with the same number", t.system(1).no_recorder == 1 && t.system(0).no_recorder == 2);
  expect("a system with no calls", same(t.system(7), SystemTally{}));

  // sweep forgets calls no longer listed, and keeps their counts.
  t.sweep({{0, 22}, {1, 10}});
  expect("sweep keeps listed calls only", t.held() == 2);
  expect("sweep keeps the counts", same(t.system(0), SystemTally{2, 1, 1, 3}));
  t.observe(0, 22, kStateMonitoring, kMonitoringUnspecified, true);
  expect("a listed call kept isn't counted again", same(t.system(0), SystemTally{2, 1, 1, 3}));
  t.sweep({});
  expect("sweep with nothing listed", t.held() == 0);

  if (failures) {
    std::printf("%d failed\n", failures);
    return 1;
  }
  std::printf("all passed\n");
  return 0;
}
