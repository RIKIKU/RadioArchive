// Command radioarchive is the RadioArchive server.
//
//	radioarchive [serve]                    run the API (the default)
//	radioarchive healthcheck                GET /healthz on the local API; exit 0 if it answers ok
//	radioarchive version                    print "radioarchive <version>"
//	radioarchive recorder add "<name>"      create a recorder and print its client key once
//	radioarchive recorder list              list recorders
//	radioarchive recorder rotate-key <name> give a recorder a new key; the old one stops at once
//	radioarchive recorder retire <name>     revoke a recorder's key for good; its calls stay
//
// Settings come from the environment:
//
//	DATABASE_URL    PostgreSQL connection URL (required by serve and recorder)
//	LISTEN_ADDR     address to listen on (default :8080)
//	RECORDINGS_DIR  the recordings volume (default /var/lib/radioarchive/recordings)
//	RECORDINGS_MIN_FREE  below this much free on the recordings volume, the
//	                oldest recordings are deleted early (default 5%)
//	RECORDINGS_EARLY_DELETE_FLOOR  calls that started within this are never
//	                deleted early, as a Go duration (default 24h)
//	TZ              the deployment's time zone, e.g. Australia/Sydney (default UTC):
//	                the nightly run's, the one downloads are named in (ADR 0014),
//	                and the one the browser shows times in (ADR 0016)
//	NIGHTLY_AT      local time of the nightly retention run, HH:MM (default 03:00, in TZ)
//	RECORDER_NOTICE_AFTER  how long a recorder is disconnected or deaf before
//	                listeners see "Some talkgroups aren't being received
//	                right now", as a Go duration (default 2m)
//	LIVE_PING       how often each listener's live socket is pinged, as a Go
//	                duration of at least 1s (default 30s). A listener's app
//	                reconnects after 1.5 times this with nothing heard (ADR 0074).
//	                Tests shorten it
//
// Heavy-use limits (SPEC.md section 6.11, ADR 0036), on the public API only:
//
//	TRUSTED_PROXY   the one reverse proxy's exact address, never a range: a request
//	                from it counts as the last address in its X-Forwarded-For.
//	                Unset, every request counts as its connecting address
//	LIMIT_REQUESTS  public API requests a minute per client (default 120)
//	LIMIT_PLAYBACK  recording playback requests a minute per client (default 600)
//	LIMIT_LIVE_PER_CLIENT  listener WebSockets open at once per client (default 4)
//	LIMIT_LIVE_TOTAL       listener WebSockets open at once in all (default 50). At
//	                either, a new one is refused; open ones are never dropped
//	LIMIT_ZIPS_PER_CLIENT  zips sent at once per client (default 2)
//	LIMIT_ZIPS_TOTAL       zips sent at once in all (default 6)
//	LIMIT_STREAMS_PER_CLIENT  speaker streams open at once per client (default 4)
//	LIMIT_STREAMS_TOTAL       speaker streams open at once in all (default 16)
//	LIMIT_ZIP_SPEED        each zip's speed, in MB/s (default 2)
//	LIMIT_ZIP_SPEED_TOTAL  all zips' speed together, in MB/s (default 8)
//
// A client is one IPv4 address or one IPv6 /64. Signed-in admins and the
// recorder client are never limited; signed-in listeners are, as everyone
// is (P3). No address is logged.
//
// Metrics (SPEC.md R90, ADR 0040), for the monitoring stack:
//
//	METRICS_TOKEN   the bearer token /metrics asks for, at least 16 characters, or
//	                METRICS_TOKEN_FILE naming a file holding it. Unset, /metrics
//	                answers 404. The reverse proxy denies /metrics
//	                (docs/deploy.md); Alloy scrapes it from inside
//	OTLP_LOGS_ENDPOINT  where each call's reception record goes (R128, ADR 0073):
//	                an OTLP/HTTP logs URL, such as http://alloy:4319/v1/logs (the
//	                monitoring snippet's receiver). Unset, none is sent
//	GRAFANA_URL     the monitoring stack's Grafana, such as https://grafana.example.org:
//	                admins' calls link to their reception there. Unset, no link
//	GRAFANA_LOKI_DATASOURCE  the UID of that Grafana's Loki data source (default loki)
//
// Backups (SPEC.md R89, ADR 0041), by the backup service:
//
//	BACKUP_STATUS_FILE  the backup service's status file, mounted read-only, which
//	                admins' pages and /metrics show. Unset, there are no backups to show
//	SETUP_EXPORT_DIR    a folder the setup export (R53) is written to when it changes,
//	                for the backup service to keep beside each night's dumps
//	AUTO_UPGRADE_STATUS_FILE  the automatic upgrade's status file (ADR 0044), mounted
//	                read-only, which admins' pages and /metrics show. Unset or
//	                missing, automatic upgrades are off
//
// Listeners' sign-in (ADR 0009), on when AUTHENTIK_URL is set:
//
//	APP_URL                 the radio's public URL, e.g. https://radio.example.org
//	AUTHENTIK_URL           Authentik's public URL, its own subdomain
//	AUTHENTIK_INTERNAL_URL  how the API reaches Authentik, e.g. http://authentik-server:9000
//	                        (default: AUTHENTIK_URL)
//	OIDC_CLIENT_ID          the radio's OIDC client and application slug (default radioarchive)
//	OIDC_CLIENT_SECRET      its secret, or OIDC_CLIENT_SECRET_FILE naming a file holding it
//
//	INITIAL_ADMIN_EMAIL     the first admin's email (ADR 0025): while no admin exists,
//	                        the account signing in with it, proven by Authentik,
//	                        becomes admin. Once any admin exists it does nothing
//	AUTHENTIK_API_TOKEN     the radio's accounts service account's Authentik token, or
//	                        AUTHENTIK_API_TOKEN_FILE naming a file holding it (ADR 0033):
//	                        disabling, enabling and deleting an account reach Authentik
//	                        with it. Without it they change the radio only, and say so
//
// Beside PagerArchive (SPEC.md R102, R104; ADR 0056), each unset standalone:
//
//	PAGERARCHIVE_URL        PagerArchive's public URL: the app switcher in the top bar
//	                        (and in the phone app, from the catalogue's pagerarchive_url)
//	                        and the silent sign-in check, once a browser session (R103);
//	                        only PagerArchive's users (the pagerarchive_user claim) and
//	                        radio admins may sign in, and LISTENER_SIGNUP is ignored (ADR 0066);
//	                        and a signed-in account is shown the shared sign-in's passkey
//	                        pages, PagerArchive's, in the account menu (R137; ADR 0079)
//	PAGERARCHIVE_NAME       the switcher's name for it (default Pager)
//	LOOK_COOKIE_DOMAIN      the parent domain the apps share the look cookie on, such
//	                        as example.org for radio.example.org; APP_URL must be in it
//
// The secret and the token are never logged. A signed-in listener's saved
// settings live in the radio's own database (ADR 0021), and so do
// accounts' roles (ADR 0025): nothing the token can change makes anyone a
// radio admin.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata" // TZ's zone wherever the binary runs (ADR 0016)

	"github.com/RIKIKU/RadioArchive/internal/account"
	"github.com/RIKIKU/RadioArchive/internal/backup"
	"github.com/RIKIKU/RadioArchive/internal/gate"
	"github.com/RIKIKU/RadioArchive/internal/limits"
	"github.com/RIKIKU/RadioArchive/internal/otlplog"
	"github.com/RIKIKU/RadioArchive/internal/public"
	"github.com/RIKIKU/RadioArchive/internal/retention"
	"github.com/RIKIKU/RadioArchive/internal/server"
	"github.com/RIKIKU/RadioArchive/internal/store"
	"github.com/RIKIKU/RadioArchive/internal/telemetry"
	"github.com/RIKIKU/RadioArchive/internal/upgrade"
	"github.com/RIKIKU/RadioArchive/internal/version"
	"github.com/RIKIKU/RadioArchive/web"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	cmd := "serve"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	var err error
	switch cmd {
	case "serve":
		err = serve(log)
	case "healthcheck":
		err = healthcheck()
	case "version":
		// For the automatic upgrade (ADR 0044): which version is running.
		fmt.Println("radioarchive " + version.Version)
		return
	case "recorder":
		err = recorderMain(os.Args[2:], os.Stdout)
		if err != nil {
			fmt.Fprintln(os.Stderr, "radioarchive recorder:", err)
			os.Exit(1)
		}
		return
	default:
		err = fmt.Errorf("unknown command %q (want serve, healthcheck, version or recorder)", cmd)
	}
	if err != nil {
		log.Error(cmd+" failed", "error", err)
		os.Exit(1)
	}
}

func listenAddr() string {
	if a := os.Getenv("LISTEN_ADDR"); a != "" {
		return a
	}
	return ":8080"
}

func recordingsDir() string {
	if d := os.Getenv("RECORDINGS_DIR"); d != "" {
		return d
	}
	return "/var/lib/radioarchive/recordings"
}

// recorderNoticeAfter is RECORDER_NOTICE_AFTER (R15).
func recorderNoticeAfter() (time.Duration, error) {
	v := os.Getenv("RECORDER_NOTICE_AFTER")
	if v == "" {
		return server.DefaultNoticeAfter, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("RECORDER_NOTICE_AFTER: %q isn't a duration above 0, like 2m", v)
	}
	return d, nil
}

func openStore(ctx context.Context) (*store.Store, error) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		return nil, errors.New("DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	return store.Open(ctx, url)
}

func serve(log *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	noticeAfter, err := recorderNoticeAfter()
	if err != nil {
		return err
	}
	st, err := openStore(ctx)
	if err != nil {
		return err
	}
	defer st.Close()
	log.Info("migrations applied")

	job, err := retentionJob(st, log)
	if err != nil {
		return err
	}
	go job.Run(ctx)

	// The gate, and its live feed, which the recorder endpoints hand every
	// live call to (ADR 0007). The retention job tells it when each call
	// will be deleted (ADR 0018).
	g := gate.New(st, recordingsDir(), log, gate.WithRetention(job))
	go g.Live().Run(ctx)
	// Each call's reception record (R128, ADR 0073), when there's somewhere
	// to send it.
	reception, err := receptionFromEnv(os.Getenv)
	if err != nil {
		return err
	}
	var receptionLog server.ReceptionLog
	if reception != nil {
		go reception.Run(ctx)
		receptionLog = reception
		log.Info("calls' reception records are sent over OTLP (OTLP_LOGS_ENDPOINT)")
	}
	rs, err := server.NewRecorders(st, log, server.RecordersConfig{
		RecordingsDir: recordingsDir(),
		Live:          g.Live(),
		ServerVersion: version.Version,
		// The recorder notice goes out on the live feed (R15).
		Notice:      g.Live(),
		NoticeAfter: noticeAfter,
		// A quiet talkgroup comes back at its first call (R117).
		Heard:     g,
		Reception: receptionLog,
	})
	if err != nil {
		return err
	}
	go rs.Run(ctx)

	sc, err := signInFromEnv(os.Getenv)
	if err != nil {
		return err
	}
	lc, err := limits.FromEnv(os.Getenv)
	if err != nil {
		return err
	}
	if !sc.on() {
		log.Warn("listener sign-in is off: AUTHENTIK_URL isn't set. Listening works as ever; nobody can save to an account")
	}
	ops, err := operationsFromEnv(os.Getenv)
	if err != nil {
		return err
	}
	ops.reception = reception
	if ops.metricsToken == "" {
		log.Info("metrics are off: METRICS_TOKEN isn't set, so /metrics answers 404")
	}
	if signUpIgnored(os.Getenv) {
		log.Warn("LISTENER_SIGNUP=true is ignored beside PagerArchive (PAGERARCHIVE_URL is set): " +
			"a radio account comes only from a PagerArchive invitation, so nobody can sign up here (ADR 0066)")
	}
	ops.closing = ctx
	handler, acc, admin, err := apiHandler(st, log, rs, g, job, sc, lc, ops)
	if err != nil {
		return err
	}
	if ops.exportDir != "" {
		go writeSetupExports(ctx, admin, ops.exportDir, log)
	}
	// Expired listener sessions are deleted hourly (ADR 0022).
	go acc.Run(ctx)
	// No ReadTimeout or WriteTimeout: each would cut off what's meant to
	// run long, a recorder's upload, a zip (R72) or a recording played
	// from a slow phone. A zip has its own minimum speed instead
	// (limits.ZipMinSpeed), a listener's socket its pings (ADR 0074), and
	// a WebSocket clears these deadlines when it's taken over. IdleTimeout
	// closes a kept-alive connection that asks for nothing more.
	srv := &http.Server{
		Addr:              listenAddr(),
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		ConnContext:       public.ConnContext,
	}
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	log.Info("listening", "addr", srv.Addr, "version", version.Version)

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	log.Info("shutting down")
	shutCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(shutCtx)
}

// apiHandler is everything the API serves: the recorder client's endpoints,
// the public API, which reads only through the hidden-talkgroup gate (ADR
// 0004), listeners' sign-in and account, the admin API, and the browser app
// built into the binary (web), which serves no data.
//
// Sign-in (internal/account, ADR 0009) saves listeners' preferences, in
// RadioArchive's database (ADR 0021), where its sessions are kept too (ADR
// 0022). The admin API (server.WithAdmin) is behind the account's admin
// check (ADR 0025): a live session whose account's row says admin and
// active, read at every request. Public routes still see no cookie, so an
// admin hears and sees exactly what anyone does (P3). With sign-in off,
// nobody is an admin, and every admin route answers 401. The account is
// returned for serve to run its hourly sweep of expired sessions.
//
// The metrics (ADR 0040) are at /metrics, for the bearer of metricsToken;
// with none, /metrics answers 404.
func apiHandler(st *store.Store, log *slog.Logger, rs *server.Recorders, g *gate.Gate, job *retention.Job, sc signInConfig, lc limits.Config, ops operations) (*server.API, *account.Service, *server.Admin, error) {
	sc.silent = ops.combined.PagerArchiveURL != ""
	sc.pagerArchiveOnly = ops.combined.PagerArchiveURL != ""
	sc.passkeys = ops.combined.PagerArchiveURL != ""
	sc.deleteAuthentikUsers = ops.combined.PagerArchiveURL == ""
	// Features being tried out (ADR 0082): what's left of one no longer
	// declared goes as the API starts.
	feats, err := sc.features(st, log)
	if err != nil {
		return nil, nil, nil, err
	}
	if st != nil {
		pctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		err := feats.Prune(pctx)
		cancel()
		if err != nil {
			return nil, nil, nil, err
		}
	}
	acc, err := sc.service(g, st, feats, log)
	if err != nil {
		return nil, nil, nil, err
	}
	lim, err := limits.New(lc)
	if err != nil {
		return nil, nil, nil, err
	}
	admin, err := server.NewAdmin(st, log, acc, recordingsDir())
	if err != nil {
		return nil, nil, nil, err
	}
	// The deployment's clock: the talkgroup table's 30 days (ADR 0026).
	admin.WithClock(time.Now).WithRetention(job).WithRecorders(rs).WithListenerSessions(acc).WithAccounts(acc).WithQuiet(g).WithFeatures(feats)
	reg := telemetry.NewRegistry(telemetry.All)
	reg.Add(telemetry.Process(version.Version, time.Now()), rs, g.Live(), lim, job)
	if ops.backup != nil {
		admin.WithBackup(ops.backup)
		reg.Add(ops.backup)
	}
	if ops.upgrade != nil {
		admin.WithUpgrade(ops.upgrade)
		reg.Add(ops.upgrade)
	}
	if ops.reception != nil {
		reg.Add(ops.reception)
	}
	if ops.grafana.URL != "" {
		admin.WithGrafana(ops.grafana)
	}
	return server.New(st, log, server.WithRecorders(rs), server.WithPublic(public.New(g, log, public.WithLocation(deploymentZone()),
		public.WithPagerArchive(ops.combined.PagerArchiveURL, ops.combined.PagerArchiveName), public.WithLivePing(ops.livePing), public.WithClosing(ops.closing))),
		server.WithAccount(acc), server.WithAdmin(admin), server.WithApp(web.New().Combined(ops.combined).AppLinks(ops.appLinks)),
		// Admins are exempt, by the same check as the admin API's (R70).
		// Play on a speaker is being tried out: its stream opens only for
		// those it's open to (ADR 0082).
		server.WithStreamGate(feats),
		server.WithLimits(lim, acc), server.WithMetrics(reg, ops.metricsToken)), acc, admin, nil
}

// operations are the settings for running the deployment: the metrics
// token (ADR 0040), the backup's status file and the setup export's
// folder (ADR 0041), how the app runs beside PagerArchive (ADR 0056), and
// the Android apps that may open its links (ADR 0058).
type operations struct {
	metricsToken string
	backup       *backup.Reader
	exportDir    string
	upgrade      *upgrade.Reader
	combined     web.Combined
	appLinks     []web.AppLink
	// reception sends each call's reception record (ADR 0073); grafana is
	// where admins' calls link to it.
	reception *otlplog.Exporter
	grafana   server.Grafana
	// livePing is how often listeners' sockets are pinged (ADR 0074).
	livePing time.Duration
	// closing ends the speakers' streams as the server stops (ADR 0081);
	// nil never does.
	closing context.Context
}

// livePingFromEnv is LIVE_PING (ADR 0074): public.DefaultLivePing when
// unset.
func livePingFromEnv(getenv func(string) string) (time.Duration, error) {
	v := strings.TrimSpace(getenv("LIVE_PING"))
	if v == "" {
		return public.DefaultLivePing, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil || d < time.Second {
		return 0, fmt.Errorf("LIVE_PING: %q isn't a duration of at least 1s, like 30s", v)
	}
	return d, nil
}

// receptionFromEnv is the exporter for OTLP_LOGS_ENDPOINT (R128, ADR 0073):
// nil, and nothing sent, when it's unset.
func receptionFromEnv(getenv func(string) string) (*otlplog.Exporter, error) {
	endpoint := strings.TrimSpace(getenv("OTLP_LOGS_ENDPOINT"))
	if endpoint == "" {
		return nil, nil
	}
	e, err := otlplog.New(otlplog.Config{Endpoint: endpoint, Service: telemetry.ReceptionService, Metric: telemetry.ReceptionRecords})
	if err != nil {
		return nil, fmt.Errorf("OTLP_LOGS_ENDPOINT: %w", err)
	}
	return e, nil
}

// grafanaFromEnv is GRAFANA_URL and GRAFANA_LOKI_DATASOURCE (ADR 0073): the
// URL with no trailing slash, or none, and no link, when it's unset.
func grafanaFromEnv(getenv func(string) string) (server.Grafana, error) {
	raw := strings.TrimSpace(getenv("GRAFANA_URL"))
	if raw == "" {
		return server.Grafana{}, nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return server.Grafana{}, fmt.Errorf("GRAFANA_URL: %q isn't an http or https URL with no query, like https://grafana.example.org", raw)
	}
	loki := strings.TrimSpace(getenv("GRAFANA_LOKI_DATASOURCE"))
	if loki == "" {
		loki = "loki"
	}
	if len(loki) > 40 || strings.ContainsFunc(loki, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_')
	}) {
		return server.Grafana{}, fmt.Errorf("GRAFANA_LOKI_DATASOURCE: %q isn't a Grafana data source UID (letters, digits, - and _)", loki)
	}
	return server.Grafana{URL: strings.TrimRight(raw, "/"), LokiDatasource: loki}, nil
}

// operationsFromEnv reads METRICS_TOKEN (or its file), BACKUP_STATUS_FILE,
// SETUP_EXPORT_DIR, AUTO_UPGRADE_STATUS_FILE, ANDROID_APP_LINKS and the
// combined deployment's settings (combinedFromEnv).
func operationsFromEnv(getenv func(string) string) (operations, error) {
	mt, err := metricsToken(getenv)
	if err != nil {
		return operations{}, err
	}
	cb, err := combinedFromEnv(getenv)
	if err != nil {
		return operations{}, err
	}
	al, err := web.ParseAppLinks(getenv("ANDROID_APP_LINKS"))
	if err != nil {
		return operations{}, err
	}
	gf, err := grafanaFromEnv(getenv)
	if err != nil {
		return operations{}, err
	}
	lp, err := livePingFromEnv(getenv)
	if err != nil {
		return operations{}, err
	}
	ops := operations{metricsToken: mt, exportDir: getenv("SETUP_EXPORT_DIR"), combined: cb, appLinks: al, grafana: gf, livePing: lp}
	if f := getenv("BACKUP_STATUS_FILE"); f != "" {
		ops.backup = backup.New(f, nil)
	}
	if f := getenv("AUTO_UPGRADE_STATUS_FILE"); f != "" {
		ops.upgrade = upgrade.New(f, nil)
	}
	return ops, nil
}

// SetupExportEvery is how often the setup is read for the backup's setup
// export (ADR 0041); it's written when it has changed, so a night's copy is
// at most this old.
const SetupExportEvery = time.Minute

// writeSetupExports writes the setup export to dir at start and whenever
// the setup has changed, checking every SetupExportEvery, until ctx ends. A
// failure is logged once, and tried again at the next check.
func writeSetupExports(ctx context.Context, admin *server.Admin, dir string, log *slog.Logger) {
	t := time.NewTicker(SetupExportEvery)
	defer t.Stop()
	var last []byte
	failing := false
	for {
		b, err := admin.WriteSetupExport(ctx, dir, last)
		switch {
		case err != nil && ctx.Err() == nil && !failing:
			log.Warn("couldn't write the setup export for the backup", "error", err)
			failing = true
		case err == nil:
			last, failing = b, false
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// metricsToken is METRICS_TOKEN, or the contents of METRICS_TOKEN_FILE: ""
// when neither is set, and metrics are off.
func metricsToken(getenv func(string) string) (string, error) {
	if getenv("METRICS_TOKEN") == "" && getenv("METRICS_TOKEN_FILE") == "" {
		return "", nil
	}
	t, err := secret(getenv, "METRICS_TOKEN")
	if err != nil {
		return "", err
	}
	if len(t) < 16 {
		return "", errors.New("METRICS_TOKEN must be at least 16 characters: openssl rand -hex 32 makes one")
	}
	return t, nil
}

// deploymentZone is TZ's zone, loaded by its name so the public API can tell
// the browser which zone to show times in (ADR 0016); Go calls the zone it
// reads from TZ "Local". The zone database is in the binary (time/tzdata),
// so TZ works wherever it runs. TZ unset, or a zone it doesn't know, is
// time.Local, as the retention job reads it.
func deploymentZone() *time.Location {
	name := strings.TrimPrefix(os.Getenv("TZ"), ":")
	if name == "" {
		return time.Local
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return time.Local
	}
	return loc
}

// retentionJob is the nightly retention job and the low-disk check (R88),
// on the real clock and the real volume. The binary only runs it on its
// schedule: no route, setting or signal triggers a run.
func retentionJob(st *store.Store, log *slog.Logger) (*retention.Job, error) {
	cfg := retention.Config{Store: st, Dir: recordingsDir(), Log: log}
	if v := os.Getenv("RECORDINGS_MIN_FREE"); v != "" {
		f, err := retention.ParsePercent(v)
		if err != nil {
			return nil, fmt.Errorf("RECORDINGS_MIN_FREE: %w", err)
		}
		cfg.MinFree = f
	}
	if v := os.Getenv("RECORDINGS_EARLY_DELETE_FLOOR"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			return nil, fmt.Errorf("RECORDINGS_EARLY_DELETE_FLOOR: %q isn't a duration above 0, like 24h", v)
		}
		cfg.EarlyDeleteFloor = d
	}
	if v := os.Getenv("NIGHTLY_AT"); v != "" {
		at, err := retention.ParseAt(v)
		if err != nil {
			return nil, fmt.Errorf("NIGHTLY_AT: %w", err)
		}
		cfg.At = at
	}
	return retention.New(cfg)
}

func recorderMain(args []string, out io.Writer) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	st, err := openStore(ctx)
	if err != nil {
		return err
	}
	defer st.Close()
	return recorderCommand(ctx, st, args, out)
}

// healthcheck is for the container's health check: the image is distroless
// and has no curl.
func healthcheck() error {
	_, port, err := net.SplitHostPort(listenAddr())
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get("http://127.0.0.1:" + port + "/healthz")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("/healthz answered %s", resp.Status)
	}
	return nil
}
