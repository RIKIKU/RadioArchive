package telemetry

// The allowlist: every metric the API exports (SPEC.md R90; ADR 0040).
// The alert rules and dashboards (deploy/monitoring) use these names.
var (
	BuildInfo = &Desc{Name: "radioarchive_build_info", Type: Gauge, Labels: []string{"version"},
		Help: "Always 1: the API's version."}

	// Recorders and their signals (R6, R14), one series per active
	// recorder, named as admins named it.
	RecorderConnected = &Desc{Name: "radioarchive_recorder_connected", Type: Gauge, Labels: []string{"recorder"},
		Help: "1 while the recorder's client has its live connection open."}
	RecorderSignal = &Desc{Name: "radioarchive_recorder_signal", Type: Gauge, Labels: []string{"recorder", "signal"},
		Help: "1 while a recorder's signal is tripped: disconnected, deaf (or down) or quiet (R14)."}
	RecorderDeaf = &Desc{Name: "radioarchive_recorder_deaf", Type: Gauge, Labels: []string{"recorder", "reason"},
		Help: "1 while a recorder is deaf, by why: no_heartbeat (trunk-recorder down) or decode_rate (a control channel lost)."}
	RecorderQuietAfter = &Desc{Name: "radioarchive_recorder_quiet_after_seconds", Type: Gauge, Labels: []string{"recorder"},
		Help: "A recorder's quiet threshold, where an admin set one (R14)."}
	RecorderLastCall = &Desc{Name: "radioarchive_recorder_last_call_timestamp_seconds", Type: Gauge, Labels: []string{"recorder"},
		Help: "When the recorder's last call started."}
	RecorderLastConnected = &Desc{Name: "radioarchive_recorder_last_connected_timestamp_seconds", Type: Gauge, Labels: []string{"recorder"},
		Help: "When the recorder's client last connected."}
	RecorderClient = &Desc{Name: "radioarchive_recorder_client_info", Type: Gauge, Labels: []string{"recorder", "version"},
		Help: "Always 1: the version the recorder's client last connected with."}
	RecorderOutOfDate = &Desc{Name: "radioarchive_recorder_client_out_of_date", Type: Gauge, Labels: []string{"recorder"},
		Help: "1 when the recorder's client is behind the server's minor version (R6). It is still accepted: upgrade it by hand (R86)."}
	RecorderDecodeRate = &Desc{Name: "radioarchive_recorder_decode_rate", Type: Gauge, Labels: []string{"recorder", "short_name"},
		Help: "Control-channel messages a second, per system the recorder's plugin reports (R14)."}
	RecorderQueueEntries = &Desc{Name: "radioarchive_recorder_queue_entries", Type: Gauge, Labels: []string{"recorder"},
		Help: "Recordings in the recorder client's queue, not yet uploaded (R5), from its last heartbeat."}
	RecorderQueueOldest = &Desc{Name: "radioarchive_recorder_queue_oldest_age_seconds", Type: Gauge, Labels: []string{"recorder"},
		Help: "How old the oldest recording in the recorder client's queue is (R5), from its last heartbeat."}
	RecorderLastHeartbeat = &Desc{Name: "radioarchive_recorder_last_heartbeat_timestamp_seconds", Type: Gauge, Labels: []string{"recorder"},
		Help: "When the recorder's client last sent a heartbeat on this connection."}
	SignalsTripped = &Desc{Name: "radioarchive_recorder_signals_tripped_total", Type: Counter, Labels: []string{"signal"},
		Help: "Times a recorder's signal went from clear to tripped."}
	RecorderNotice = &Desc{Name: "radioarchive_recorder_notice_active", Type: Gauge,
		Help: "1 while listeners see \"Some talkgroups aren't being received right now\" (R15)."}
	ClientsOutOfDate = &Desc{Name: "radioarchive_recorder_clients_out_of_date_total", Type: Counter,
		Help: "Live connections opened by a recorder client behind the server's minor version (R6)."}
	RecorderErrors = &Desc{Name: "radioarchive_recorder_protocol_events_total", Type: Counter, Labels: []string{"kind"},
		Help: "Recorder protocol events: frames for unstarted calls, unknown types, sockets closed for bad input or a revoked key, bad heartbeat systems, calls withdrawn because trunk-recorder concluded them without a recording."}
	Uploads = &Desc{Name: "radioarchive_recorder_uploads_total", Type: Counter, Labels: []string{"status"},
		Help: "Recording uploads, by their answer."}

	// The recorder host's size and load (ADR 0067), from the client's
	// heartbeat, and the calls the recorder is decoding at once: together
	// they say how much CPU a recorder host needs per simultaneous call.
	// The host series are written only while the client is connected and
	// sending them, so they go stale when it disconnects.
	RecorderHostCPU = &Desc{Name: "radioarchive_recorder_host_cpu_seconds_total", Type: Counter, Labels: []string{"recorder", "mode"},
		Help: "The recorder host's CPU time since it booted, summed over its CPUs: busy (every mode but idle and iowait) or total. rate(busy) / rate(total) * cpus is cores busy."}
	RecorderHostCPUs = &Desc{Name: "radioarchive_recorder_host_cpus", Type: Gauge, Labels: []string{"recorder"},
		Help: "CPUs the recorder host has."}
	RecorderHostLoad1 = &Desc{Name: "radioarchive_recorder_host_load1", Type: Gauge, Labels: []string{"recorder"},
		Help: "The recorder host's load average over 1 minute."}
	RecorderHostLoad5 = &Desc{Name: "radioarchive_recorder_host_load5", Type: Gauge, Labels: []string{"recorder"},
		Help: "The recorder host's load average over 5 minutes."}
	RecorderHostLoad15 = &Desc{Name: "radioarchive_recorder_host_load15", Type: Gauge, Labels: []string{"recorder"},
		Help: "The recorder host's load average over 15 minutes."}
	RecorderHostMemory = &Desc{Name: "radioarchive_recorder_host_memory_bytes", Type: Gauge, Labels: []string{"recorder", "kind"},
		Help: "The recorder host's memory: total, and available (MemAvailable)."}
	RecorderHostInfo = &Desc{Name: "radioarchive_recorder_host_info", Type: Gauge, Labels: []string{"recorder", "cpu_model"},
		Help: "Always 1: the recorder host's CPU model, as /proc/cpuinfo names it (unknown when it doesn't)."}
	RecorderCallsActive = &Desc{Name: "radioarchive_recorder_calls_active", Type: Gauge, Labels: []string{"recorder"},
		Help: "Calls the recorder is decoding now: started on its live connection, not ended, and heard of in the last minute (a call whose end was lost stops counting then). Refused calls count: the recorder decodes them all the same."}
	RecorderCallsStarted = &Desc{Name: "radioarchive_recorder_calls_started_total", Type: Counter, Labels: []string{"recorder"},
		Help: "Calls started on the recorder's live connection since the API started, refused ones included."}

	// The recorder's call quality (ADR 0069), per recorder and system
	// (shortName), never per talkgroup or frequency. How well each call was
	// decoded comes with its call_end, counted since the API started.
	RecorderCallAudio = &Desc{Name: "radioarchive_recorder_call_audio_seconds_total", Type: Counter, Labels: []string{"recorder", "short_name"},
		Help: "Seconds of audio in the calls the recorder concluded with a recording, refused ones included. rate(decode errors) / rate(this) is decode errors a second of audio."}
	RecorderCallErrors = &Desc{Name: "radioarchive_recorder_call_decode_errors_total", Type: Counter, Labels: []string{"recorder", "short_name"},
		Help: "Decode errors in those calls, summed over their transmissions: the bit errors the P25 decoder found in their voice frames and frame headers."}
	RecorderCallSpikes = &Desc{Name: "radioarchive_recorder_call_spikes_total", Type: Counter, Labels: []string{"recorder", "short_name"},
		Help: "Spikes in those calls, summed over their transmissions: voice frames with more bit errors than the decoder had been seeing (over the spread of its last 20)."}
	RecorderCallErrorRate = &Desc{Name: "radioarchive_recorder_call_decode_error_rate", Type: Histogram, Labels: []string{"recorder", "short_name"},
		Buckets: []float64{0, 0.25, 0.5, 1, 2, 5, 10, 25},
		Help:    "Each call's decode errors a second of its audio (calls with audio only); the 0 bucket counts the calls decoded without an error."}
	RecorderCallFreqError = &Desc{Name: "radioarchive_recorder_call_frequency_error_hz", Type: Histogram, Labels: []string{"recorder", "short_name"},
		Buckets: []float64{-2000, -1000, -500, -250, -100, -50, -25, 0, 25, 50, 100, 250, 500, 1000, 2000},
		Help:    "The recorder's tuning error when each call ended, in Hz, signed: sum / count is the mean offset, a steady one a tuning (ppm) correction."}
	// Calls missed and encrypted come from the heartbeat as totals since
	// the recorder's plugin started, so they reset when it restarts, and
	// are written only while the client is connected.
	RecorderCallsMissed = &Desc{Name: "radioarchive_recorder_calls_missed_total", Type: Counter, Labels: []string{"recorder", "short_name", "reason"},
		Help: "Calls the recorder heard granted but couldn't record, since its plugin started: no_recorder (none free), priority (fewer free than the talkgroup's priority asks for) or no_source (no source covers the frequency)."}
	RecorderCallsEncrypted = &Desc{Name: "radioarchive_recorder_calls_encrypted_total", Type: Counter, Labels: []string{"recorder", "short_name"},
		Help: "Encrypted calls the recorder heard, recorded or not, since its plugin started."}

	// Each call's reception record (ADR 0073), sent over OTLP to the
	// monitoring stack's Loki.
	ReceptionRecords = &Desc{Name: "radioarchive_reception_records_total", Type: Counter, Labels: []string{"result"},
		Help: "Calls' reception records (ADR 0073) sent to OTLP_LOGS_ENDPOINT (sent), dropped from the exporter's full queue (dropped), or lost to a send the endpoint refused or that failed (failed)."}

	// Calls.
	CallsRejected = &Desc{Name: "radioarchive_calls_rejected_total", Type: Counter, Labels: []string{"reason"},
		Help: "Calls refused since the API started (R12, R17, R18): not_attached, unknown_talkgroup or ignored_talkgroup."}
	FramesRefused = &Desc{Name: "radioarchive_live_frames_refused_total", Type: Counter,
		Help: "Live frames of refused calls (R12, R17, R18)."}
	RejectedUnattached = &Desc{Name: "radioarchive_rejected_unattached_calls", Type: Gauge, Labels: []string{"recorder", "short_name"},
		Help: "Calls rejected from a recorder and shortName not attached to a system, over the retention period (R12)."}
	RejectedTalkgroup = &Desc{Name: "radioarchive_rejected_talkgroup_calls", Type: Gauge, Labels: []string{"system", "talkgroup", "reason"},
		Help: "Calls rejected on an unknown or ignored talkgroup, over the retention period (R17, R18)."}
	RecordingsMissing = &Desc{Name: "radioarchive_recordings_missing", Type: Gauge,
		Help: "Calls that ended between 10 minutes and 24 hours ago whose recording hasn't arrived (R19)."}
	OverlappingCalls = &Desc{Name: "radioarchive_overlapping_calls", Type: Gauge, Labels: []string{"system", "talkgroup", "recorder", "other_recorder"},
		Help: "Overlapping calls from two recorders on one system and talkgroup in the last 24 hours (R13)."}

	// The live feed (R36-R38).
	LiveDelay = &Desc{Name: "radioarchive_live_delay_seconds", Type: Histogram,
		Buckets: []float64{0.1, 0.25, 0.5, 0.75, 1, 1.5, 2, 3, 5, 10, 30},
		Help:    "From a live call's first PCM at the recorder to the server passing its first frame to listeners (R38)."}
	LiveFrames = &Desc{Name: "radioarchive_live_frames_total", Type: Counter, Labels: []string{"result"},
		Help: "Live frames queued for listeners (sent), or dropped from a slow listener's full queue (dropped)."}
	LiveEvents = &Desc{Name: "radioarchive_live_events_total", Type: Counter, Labels: []string{"kind"},
		Help: "Live feed events: slow listeners closed, calls withdrawn (R31), delayed calls released and recovered (R23), failed checks."}
	LiveSockets = &Desc{Name: "radioarchive_live_sockets", Type: Gauge,
		Help: "Listener WebSockets open (R71). Admins let in over a cap aren't counted."}
	LiveSocketsLimit = &Desc{Name: "radioarchive_live_sockets_limit", Type: Gauge,
		Help: "LIMIT_LIVE_TOTAL: listener WebSockets open at once in all (R71)."}
	LiveFull = &Desc{Name: "radioarchive_live_full", Type: Gauge,
		Help: "1 while every listener WebSocket the radio allows is open: new listeners see \"The radio is full\" (R71)."}
	ZipsOpen = &Desc{Name: "radioarchive_zips_open", Type: Gauge,
		Help: "Zips being sent (R72)."}
	StreamsOpen = &Desc{Name: "radioarchive_streams_open", Type: Gauge,
		Help: "Speaker streams being played (R141). Admins let in over a cap aren't counted."}
	StreamsLimit = &Desc{Name: "radioarchive_streams_limit", Type: Gauge,
		Help: "LIMIT_STREAMS_TOTAL: speaker streams open at once in all (R141)."}
	LimitHits = &Desc{Name: "radioarchive_limit_hits_total", Type: Counter, Labels: []string{"limit"},
		Help: "Requests refused over a heavy-use limit (R70-R73, R141): requests, playback, live, zip or stream."}

	// The recordings volume and retention (R88).
	DiskBytes = &Desc{Name: "radioarchive_recordings_volume_bytes", Type: Gauge,
		Help: "The recordings volume's size."}
	DiskFree = &Desc{Name: "radioarchive_recordings_volume_free_bytes", Type: Gauge,
		Help: "Space left on the recordings volume."}
	DiskState = &Desc{Name: "radioarchive_recordings_volume_state", Type: Gauge, Labels: []string{"state"},
		Help: "1 for the volume's state: ok, warning (under 15 % free), low (retention being shortened) or full (R88)."}
	DiskMinFree = &Desc{Name: "radioarchive_recordings_volume_min_free_ratio", Type: Gauge,
		Help: "RECORDINGS_MIN_FREE, as a fraction."}
	Retention = &Desc{Name: "radioarchive_retention_deleted_total", Type: Counter, Labels: []string{"kind"},
		Help: "Recordings deleted: expired (the nightly run), orphans (files with no row), shortened (early, for low disk)."}
	VolumeFull = &Desc{Name: "radioarchive_recordings_volume_full_total", Type: Counter,
		Help: "Times \"recordings volume full\" was raised (R88)."}
	NightlyLast = &Desc{Name: "radioarchive_nightly_last_run_timestamp_seconds", Type: Gauge, Labels: []string{"status"},
		Help: "When the nightly run last finished, ok or failed."}

	// Backups (R89; ADR 0041), from the backup service's status file.
	BackupFailing = &Desc{Name: "radioarchive_backup_failing", Type: Gauge,
		Help: "1 when the last backup failed, or the last good one is more than 36 hours old (R89)."}
	BackupLastGood = &Desc{Name: "radioarchive_backup_last_good_timestamp_seconds", Type: Gauge,
		Help: "When the last good backup was made."}
	BackupBytes = &Desc{Name: "radioarchive_backup_last_good_bytes", Type: Gauge,
		Help: "The size of the last good backup's dumps."}
	BackupNights = &Desc{Name: "radioarchive_backup_nights", Type: Gauge,
		Help: "Nights of backups kept in the backup folder."}

	// Automatic upgrades (R87; ADR 0044), from the upgrade script's status.
	UpgradeFailing = &Desc{Name: "radioarchive_auto_upgrade_failing", Type: Gauge,
		Help: "1 when an automatic upgrade failed (rolled back or not), or a run stopped part way, until a later upgrade or clear."}
	UpgradeLastCheck = &Desc{Name: "radioarchive_auto_upgrade_last_check_timestamp_seconds", Type: Gauge,
		Help: "When the automatic upgrade last checked for a release."}

	// The process.
	MemoryBytes = &Desc{Name: "radioarchive_process_memory_bytes", Type: Gauge, Labels: []string{"kind"},
		Help: "The Go runtime's memory: heap in use, and everything it holds from the system (sys)."}
	Goroutines = &Desc{Name: "radioarchive_process_goroutines", Type: Gauge,
		Help: "Goroutines running."}
	StartTime = &Desc{Name: "radioarchive_process_start_time_seconds", Type: Gauge,
		Help: "When the API started."}
)

// All is the allowlist, in the order /metrics writes it. Later slices add
// to it (backups, upgrades).
var All = []*Desc{
	BuildInfo,
	RecorderConnected, RecorderSignal, RecorderDeaf, RecorderQuietAfter, RecorderLastCall, RecorderLastConnected,
	RecorderClient, RecorderOutOfDate, RecorderDecodeRate, RecorderQueueEntries, RecorderQueueOldest,
	RecorderLastHeartbeat, SignalsTripped, RecorderNotice, ClientsOutOfDate, RecorderErrors, Uploads,
	RecorderHostCPU, RecorderHostCPUs, RecorderHostLoad1, RecorderHostLoad5, RecorderHostLoad15, RecorderHostMemory, RecorderHostInfo,
	RecorderCallsActive, RecorderCallsStarted,
	RecorderCallAudio, RecorderCallErrors, RecorderCallSpikes, RecorderCallErrorRate, RecorderCallFreqError,
	RecorderCallsMissed, RecorderCallsEncrypted, ReceptionRecords,
	CallsRejected, FramesRefused, RejectedUnattached, RejectedTalkgroup, RecordingsMissing, OverlappingCalls,
	LiveDelay, LiveFrames, LiveEvents, LiveSockets, LiveSocketsLimit, LiveFull, ZipsOpen, StreamsOpen, StreamsLimit, LimitHits,
	DiskBytes, DiskFree, DiskState, DiskMinFree, Retention, VolumeFull, NightlyLast,
	BackupFailing, BackupLastGood, BackupBytes, BackupNights,
	UpgradeFailing, UpgradeLastCheck,
	MemoryBytes, Goroutines, StartTime,
}
