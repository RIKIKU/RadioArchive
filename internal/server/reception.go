package server

import (
	"time"

	cp "github.com/RIKIKU/RadioArchive/internal/clientproto"
	"github.com/RIKIKU/RadioArchive/internal/otlplog"
	"github.com/RIKIKU/RadioArchive/internal/telemetry"
)

// ReceptionLog takes each admitted call's reception record (SPEC.md R128;
// ADR 0073), for the monitoring stack's Loki. Emit must never block the
// live connection: the binary's is an otlplog.Exporter, which queues it or
// drops it.
type ReceptionLog interface {
	Emit(otlplog.Record)
}

// receptionRecord is a call's reception record: its ID, the recorder and
// system it came from, and how well it was decoded, from its call_end's
// quality (ADR 0069). Nothing of its talkgroup, units or listeners.
func receptionRecord(at time.Time, callID, recorder, shortName string, q *cp.CallQuality) otlplog.Record {
	return otlplog.Record{Time: at, Body: telemetry.ReceptionBody, Attrs: []otlplog.Attr{
		otlplog.String(telemetry.ReceptionCallID, callID),
		otlplog.String(telemetry.ReceptionRecorder, recorder),
		otlplog.String(telemetry.ReceptionShortName, shortName),
		otlplog.Int(telemetry.ReceptionDecodeErrors, int64(q.Errors)),
		otlplog.Int(telemetry.ReceptionSpikes, int64(q.Spikes)),
		otlplog.Int(telemetry.ReceptionAudioMS, q.AudioMS),
		otlplog.Int(telemetry.ReceptionFreqErrorHz, int64(q.FreqErrorHz)),
	}}
}
