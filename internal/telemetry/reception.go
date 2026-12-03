package telemetry

// A call's reception record (SPEC.md R128; ADR 0073): one OTLP log record
// for each admitted call whose call_end carried its quality (ADR 0069),
// sent to the monitoring stack's Loki. These are its names, in one place:
// the server writes them (internal/server), the monitoring snippet's
// allowlist keeps exactly ReceptionKeys (deploy/monitoring/alloy.d), and the
// admin's link to Grafana asks Loki for ReceptionCallID. Loki keeps each
// attribute as structured metadata with its dots made underscores
// (radioarchive.call_id is radioarchive_call_id).
//
// Like the metrics, it never holds a talkgroup, a unit, a frequency or
// anything of a listener's: the call's opaque ID (R60), the recorder's and
// system's names admins gave them, and four numbers.
const (
	// ReceptionService is the record's resource service.name: Loki's
	// service_name label.
	ReceptionService = "radioarchive"
	// ReceptionBody is the record's body.
	ReceptionBody = "call reception"

	ReceptionCallID       = "radioarchive.call_id"       // the call's ID, as its link (/calls/<ID>) has it
	ReceptionRecorder     = "radioarchive.recorder"      // the recorder's name, as admins gave it (R10)
	ReceptionShortName    = "radioarchive.short_name"    // the system's shortName on the recorder (R12)
	ReceptionDecodeErrors = "radioarchive.decode_errors" // decode errors, summed over the call's transmissions
	ReceptionSpikes       = "radioarchive.spikes"        // spikes, summed the same way
	ReceptionAudioMS      = "radioarchive.audio_ms"      // the call's audio, in milliseconds: what the counts are of
	ReceptionFreqErrorHz  = "radioarchive.freq_error_hz" // the recorder's tuning error as the call ended, in Hz, signed
)

// ReceptionKeys are every attribute a reception record has, in the order
// it has them.
var ReceptionKeys = []string{
	ReceptionCallID, ReceptionRecorder, ReceptionShortName,
	ReceptionDecodeErrors, ReceptionSpikes, ReceptionAudioMS, ReceptionFreqErrorHz,
}
