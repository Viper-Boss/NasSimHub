package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/human-agent65535/modemdeck/internal/agentclient"
	"github.com/human-agent65535/modemdeck/internal/agentmedia"
	"github.com/human-agent65535/modemdeck/internal/applepush"
	"github.com/human-agent65535/modemdeck/internal/auth"
	"github.com/human-agent65535/modemdeck/internal/callevents"
	"github.com/human-agent65535/modemdeck/internal/calllease"
	"github.com/human-agent65535/modemdeck/internal/calllifecycle"
	"github.com/human-agent65535/modemdeck/internal/callmedia"
	"github.com/human-agent65535/modemdeck/internal/communication"
	"github.com/human-agent65535/modemdeck/internal/diagnostics"
	"github.com/human-agent65535/modemdeck/internal/direct"
	"github.com/human-agent65535/modemdeck/internal/httpapi"
	"github.com/human-agent65535/modemdeck/internal/hubbackup"
	"github.com/human-agent65535/modemdeck/internal/license"
	"github.com/human-agent65535/modemdeck/internal/mediaapp"
	"github.com/human-agent65535/modemdeck/internal/messageevents"
	"github.com/human-agent65535/modemdeck/internal/mobilepairing"
	"github.com/human-agent65535/modemdeck/internal/networkruntime"
	"github.com/human-agent65535/modemdeck/internal/platform/database"
	"github.com/human-agent65535/modemdeck/internal/provision"
	"github.com/human-agent65535/modemdeck/internal/recording"
	"github.com/human-agent65535/modemdeck/internal/releasechannel"
	"github.com/human-agent65535/modemdeck/internal/runtimeevents"
	"github.com/human-agent65535/modemdeck/internal/rustsimbt"
	"github.com/human-agent65535/modemdeck/internal/rustsimusb"
	"github.com/human-agent65535/modemdeck/internal/secretbox"
	"github.com/human-agent65535/modemdeck/internal/store"
	"github.com/human-agent65535/modemdeck/internal/telegramruntime"
	"github.com/human-agent65535/modemdeck/internal/telegramsettings"
	"github.com/human-agent65535/modemdeck/internal/tlsmanager"
	"github.com/human-agent65535/modemdeck/internal/updaterclient"
	"github.com/human-agent65535/modemdeck/internal/webpush"
)

const hostAgentRequestTimeout = 15 * time.Second

var version = "dev"

func main() {
	if len(os.Args) >= 2 && os.Args[1] == "standby" {
		ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		code := hubbackup.RunStandby(ctx, os.Args[2:], os.Stdout)
		cancel()
		os.Exit(code)
	}
	if len(os.Args) >= 2 && os.Args[1] == "migration" {
		ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		code := hubbackup.RunMigration(ctx, os.Args[2:], os.Stdout)
		cancel()
		os.Exit(code)
	}
	logBuffer := diagnostics.NewLogBuffer(diagnostics.DefaultLogCapacity)
	logger := slog.New(logBuffer.Handler(slog.NewJSONHandler(os.Stdout, nil)))
	secureCookiesDefault, err := environmentBool("MODEMDECK_SECURE_COOKIES", true)
	if err != nil {
		logger.Error("invalid authentication configuration", "error", err)
		os.Exit(1)
	}
	listenAddress := flag.String(
		"listen",
		environmentOrDefault("MODEMDECK_LISTEN_ADDRESS", ":8080"),
		"HTTP listen address",
	)
	databasePath := flag.String("database", database.DefaultPath, "ModemDeck SQLite database path")
	agentSocketPath := flag.String("agent-socket", environmentOrDefault("MODEMDECK_AGENT_SOCKET", "/run/modemdeck/agent.sock"), "ModemDeck host agent Unix socket")
	settingsKeyFile := flag.String("settings-key-file", os.Getenv("MODEMDECK_SETTINGS_KEY_FILE"), "path to the 32-byte settings encryption key")
	recordingsPath := flag.String("recordings", environmentOrDefault("MODEMDECK_RECORDINGS_PATH", "/data/recordings"), "call recording directory")
	tlsDirectory := flag.String(
		"tls-directory",
		environmentOrDefault("MODEMDECK_TLS_DIRECTORY", "/var/lib/modemdeck/tls"),
		"Web TLS certificate state directory",
	)
	tlsHosts := flag.String(
		"tls-hosts",
		environmentOrDefault("MODEMDECK_TLS_HOSTS", "localhost,127.0.0.1,::1"),
		"comma-separated DNS names and IP addresses for automatic Web certificates",
	)
	secureCookies := flag.Bool(
		"secure-cookies",
		secureCookiesDefault,
		"mark authentication cookies for the Cloudflare HTTPS client",
	)
	flag.Parse()

	settingsSecrets, err := secretbox.OpenFile(*settingsKeyFile)
	if err != nil {
		logger.Error("load settings encryption key", "error", err)
		os.Exit(1)
	}
	if err := run(
		logger,
		*listenAddress,
		*databasePath,
		*agentSocketPath,
		*recordingsPath,
		*tlsDirectory,
		parseCommaSeparatedList(*tlsHosts),
		*secureCookies,
		settingsSecrets,
		logBuffer,
	); err != nil {
		logger.Error("ModemDeck stopped", "error", err)
		os.Exit(1)
	}
}

func run(
	logger *slog.Logger,
	listenAddress, databasePath, agentSocketPath, recordingsPath string,
	tlsDirectory string,
	tlsHosts []string,
	secureCookies bool,
	settingsSecrets *secretbox.Box,
	logBuffer *diagnostics.LogBuffer,
) error {
	ctx := context.Background()
	tlsCertificates, err := tlsmanager.Open(tlsmanager.Config{
		Directory: tlsDirectory,
		Hosts:     tlsHosts,
	})
	if err != nil {
		return fmt.Errorf("open Web TLS certificate manager: %w", err)
	}
	cloudflareOriginTLS, err := tlsmanager.OpenCloudflareOrigin(
		tlsmanager.CloudflareOriginConfig{Directory: tlsDirectory},
	)
	if err != nil {
		return fmt.Errorf("open Cloudflare origin TLS certificate manager: %w", err)
	}
	cloudflareOriginActivator, err := newCloudflareOriginTLSActivator(
		os.Getenv("MODEMDECK_CLOUDFLARE_ORIGIN_PROBE_URLS"),
	)
	if err != nil {
		return fmt.Errorf("configure Cloudflare origin TLS activation: %w", err)
	}
	cloudflareGateway, err := mobilepairing.NewCloudflareGateway(
		os.Getenv("MODEMDECK_CLOUDFLARE_READY_URL"),
	)
	if err != nil {
		return fmt.Errorf("configure Cloudflare Tunnel: %w", err)
	}
	turnProvider, err := cloudflareTURNProvider()
	if err != nil {
		return fmt.Errorf("configure call relay: %w", err)
	}
	// A pending factory reset runs HERE, before anything opens a file in the
	// data directory.
	//
	// This is the second half of clone detection: the gateway refuses to serve
	// with a data directory that came from another machine, an operator
	// confirms the reset through the setup page, and the marker written then
	// is acted on now. It has to be before database.Open because the database
	// is the largest thing being removed -- deleting it out from under an open
	// handle is how a half-reset gateway happens.
	//
	// A failure here is fatal on purpose. Continuing would start the gateway
	// with exactly the identity the reset was meant to destroy, while the
	// operator believes it is gone.
	dataDirectory := filepath.Dir(databasePath)
	if request, pending := provision.ResetPending(dataDirectory); pending {
		if err := provision.Reset(dataDirectory); err != nil {
			return fmt.Errorf("factory reset: %w", err)
		}
		logger.Warn("the data directory was reset on request",
			"reason", request.Reason,
			"previous_machine_id", request.StoredMachineID,
			"machine_id", request.CurrentMachineID,
		)
	}

	db, err := database.Open(ctx, database.Config{
		TargetPath: databasePath,
	})
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}

	repository, err := store.New(db)
	if err != nil {
		_ = db.Close()
		return fmt.Errorf("create store: %w", err)
	}
	if err := repository.RecoverInterruptedCommunicationOperations(ctx); err != nil {
		_ = db.Close()
		return fmt.Errorf("recover interrupted communication operations: %w", err)
	}
	authenticator, err := auth.NewService(repository)
	if err != nil {
		_ = db.Close()
		return fmt.Errorf("create authentication service: %w", err)
	}
	sessionMaxAge, err := environmentDuration("MODEMDECK_SESSION_MAX_AGE",
		os.Getenv("MODEMDECK_SESSION_MAX_AGE"), auth.DefaultSessionMaxAge)
	if err != nil {
		_ = db.Close()
		return err
	}
	sessionIdleTimeout, err := environmentDuration("MODEMDECK_SESSION_IDLE_TIMEOUT",
		os.Getenv("MODEMDECK_SESSION_IDLE_TIMEOUT"), auth.DefaultSessionIdleTimeout)
	if err != nil {
		_ = db.Close()
		return err
	}
	if err := authenticator.SetSessionLimits(sessionMaxAge, sessionIdleTimeout); err != nil {
		_ = db.Close()
		return fmt.Errorf("MODEMDECK_SESSION_MAX_AGE and MODEMDECK_SESSION_IDLE_TIMEOUT must each be at least %s: %w",
			auth.MinimumSessionLifetime, err)
	}
	agent, err := agentclient.New(agentSocketPath, hostAgentRequestTimeout)
	if err != nil {
		_ = db.Close()
		return fmt.Errorf("create host agent client: %w", err)
	}
	defer agent.CloseIdleConnections()
	messageEvents := messageevents.NewBuffer(messageevents.DefaultCapacity)
	callEvents := callevents.NewBuffer(callevents.DefaultCapacity)
	runtimeEvents := runtimeevents.NewHub()
	communications, err := communication.New(agent, repository, messageEvents)
	if err != nil {
		_ = db.Close()
		return fmt.Errorf("create communication service: %w", err)
	}
	communications.SetLogger(logger.With("component", "communications"))
	if err := communications.SetRuntimeEventPublisher(runtimeEvents); err != nil {
		_ = db.Close()
		return fmt.Errorf("configure communication runtime events: %w", err)
	}
	if err := communications.SetCallEventPublisher(callEvents); err != nil {
		_ = db.Close()
		return fmt.Errorf("configure call events: %w", err)
	}
	nodes, err := startNasSimHubNodes(ctx, logger, dataDirectory, repository, communications, version, db)
	if err != nil {
		_ = db.Close()
		return err
	}
	rustFleet, err := rustsimbt.NewFleet(filepath.Join(dataDirectory, "rustsimhub-transport.json"), settingsSecrets, db)
	if err != nil {
		_ = db.Close()
		return fmt.Errorf("open RustSimHub transport profiles: %w", err)
	}
	communications.SetNodeForwardPolicy(rustFleet.AllowForward)
	combined := &combinedNodes{rust: rustFleet}
	if nodes != nil {
		combined.original = nodes.fleet
	}
	if err = communications.SetNodeSource(combined); err != nil {
		_ = db.Close()
		return err
	}
	var applePushRuntime *applepush.Runtime
	applePushConfig, applePushConfigured, err := applepush.LoadConfigFromEnvironment()
	if err != nil {
		_ = db.Close()
		return fmt.Errorf("configure Apple push delivery: %w", err)
	}
	if applePushConfigured {
		applePushClient, clientErr := applepush.NewClient(applePushConfig, applepush.ClientOptions{})
		if clientErr != nil {
			_ = db.Close()
			return fmt.Errorf("create Apple push client: %w", clientErr)
		}
		applePushRuntime, err = applepush.NewRuntime(
			repository,
			applePushClient,
			messageEvents,
			callEvents,
			applepush.Options{Logger: logger.With("component", "apple_push")},
		)
		if err != nil {
			_ = db.Close()
			return fmt.Errorf("create Apple push runtime: %w", err)
		}
		logger.Info("Apple push delivery enabled", "component", "apple_push")
	} else {
		logger.Info("Apple push delivery disabled", "component", "apple_push")
	}
	webPushProxy, err := webpush.ParseProxy(os.Getenv("MODEMDECK_WEB_PUSH_PROXY"))
	if err != nil {
		_ = db.Close()
		return fmt.Errorf("configure Web Push: %w", err)
	}
	webPushRuntime, err := webpush.NewRuntime(
		ctx, repository, settingsSecrets, messageEvents, callEvents,
		webpush.Options{
			Logger:           logger.With("component", "web_push"),
			SessionExpiresAt: authenticator.SessionExpiresAt,
			MayNotify:        communications.MayNotifyOutside,
			Proxy:            webPushProxy,
		},
	)
	if err != nil {
		_ = db.Close()
		return fmt.Errorf("create Web Push runtime: %w", err)
	}
	directRuntime, err := direct.NewRuntime(
		ctx, repository, settingsSecrets, messageEvents, callEvents,
		direct.Options{
			Logger:    logger.With("component", "direct"),
			Open:      openHostSocket(agent),
			MayNotify: communications.MayNotifyOutside,
			Name:      "NasSimHub",
			Received: func(message store.DirectMessage) {
				notify, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
				defer cancel()
				webPushRuntime.AnnounceRemote(notify, message)
			},
		},
	)
	if err != nil {
		_ = db.Close()
		return fmt.Errorf("create direct connection runtime: %w", err)
	}
	callLeases, err := calllease.New(
		repository,
		communications,
		calllease.Options{
			Report: func(err error) {
				logger.Warn(
					"call ownership cleanup failed",
					"component",
					"calls",
					"error",
					err,
				)
			},
		},
	)
	if err != nil {
		_ = db.Close()
		return fmt.Errorf("create call ownership manager: %w", err)
	}
	mediaOpener, err := agentmedia.New(agentSocketPath, repository, agentmedia.Options{})
	if err != nil {
		_ = db.Close()
		return fmt.Errorf("create host media opener: %w", err)
	}
	var endpointOpener callmedia.MediaEndpointOpener = mediaOpener
	if combined != nil {
		endpointOpener, err = agentmedia.NewNodeMux(mediaOpener, combined, repository)
		if err != nil {
			_ = db.Close()
			return fmt.Errorf("create Node media opener: %w", err)
		}
	}
	mediaUDPPort, err := parseMediaUDPPort(os.Getenv("MODEMDECK_CALL_MEDIA_UDP_PORT"))
	if err != nil {
		_ = db.Close()
		return err
	}
	mediaCore, err := callmedia.New(callmedia.Options{
		EndpointOpener: endpointOpener,
		PublicIPs:      parseCommaSeparatedList(os.Getenv("MODEMDECK_CALL_MEDIA_PUBLIC_IPS")),
		UDPPort:        mediaUDPPort,
		OnOwnerStateChange: func(callID string, connected bool) {
			if connected {
				callLeases.MediaConnected(callID)
				return
			}
			callLeases.MediaDisconnected(callID)
		},
	})
	if err != nil {
		_ = db.Close()
		return fmt.Errorf("create WebRTC media core: %w", err)
	}
	callMedia, err := mediaapp.New(
		communications,
		repository,
		mediaCore,
		mediaapp.Options{RTCProvider: turnProvider},
	)
	if err != nil {
		_ = mediaCore.Close(context.Background())
		_ = db.Close()
		return fmt.Errorf("create call media service: %w", err)
	}
	recordings, err := recording.New(repository, mediaCore, recording.Options{
		RootDirectory: recordingsPath,
		OnChange: func() {
			runtimeEvents.Publish(runtimeevents.Change{
				Durable:  true,
				Sections: runtimeevents.SectionCalls,
			})
		},
		Report: func(err error) {
			logger.Warn("call recording worker failed", "component", "recording", "error", err)
		},
	})
	if err != nil {
		_ = mediaCore.Close(context.Background())
		_ = db.Close()
		return fmt.Errorf("create call recording service: %w", err)
	}
	if err := recordings.Recover(ctx); err != nil {
		_ = recordings.Close(context.Background())
		_ = mediaCore.Close(context.Background())
		_ = db.Close()
		return fmt.Errorf("recover call recordings: %w", err)
	}
	callLifecycle, err := calllifecycle.New(callMedia, recordings, callLeases)
	if err != nil {
		_ = recordings.Close(context.Background())
		_ = mediaCore.Close(context.Background())
		_ = db.Close()
		return fmt.Errorf("create call lifecycle coordinator: %w", err)
	}
	if err := communications.SetCallLifecycleObserver(callLifecycle); err != nil {
		_ = recordings.Close(context.Background())
		_ = mediaCore.Close(context.Background())
		_ = db.Close()
		return fmt.Errorf("configure call media lifecycle: %w", err)
	}
	telegramSettings, err := telegramsettings.New(repository, settingsSecrets)
	if err != nil {
		_ = recordings.Close(context.Background())
		_ = mediaCore.Close(context.Background())
		_ = db.Close()
		return fmt.Errorf("create Telegram settings service: %w", err)
	}
	telegramRuntime, err := telegramruntime.New(
		telegramSettings,
		communications,
		repository,
		telegramruntime.Options{
			Logger:        logger.With("component", "telegram"),
			RuntimeEvents: runtimeEvents,
		},
	)
	if err != nil {
		_ = recordings.Close(context.Background())
		_ = mediaCore.Close(context.Background())
		_ = db.Close()
		return fmt.Errorf("create Telegram runtime: %w", err)
	}
	networkRuntime, err := networkruntime.New(
		repository,
		settingsSecrets,
		agent,
		networkruntime.Options{
			RuntimeEvents: runtimeEvents,
			Report: func(err error) {
				logger.Warn("network runtime synchronization failed", "component", "network", "error", err)
			},
		},
	)
	if err != nil {
		_ = recordings.Close(context.Background())
		_ = mediaCore.Close(context.Background())
		_ = db.Close()
		return fmt.Errorf("create network runtime: %w", err)
	}
	// Without an updater the api asks the signed release channel itself, so
	// it can at least say a release exists. It used to ask the GitHub
	// releases API for the private source repository, which answers 404 to
	// everyone without a token: every gateway reported "no release" forever.
	channelURLs, droppedChannelURLs := releasechannel.ParseURLs(os.Getenv("MODEMDECK_RELEASE_CHANNEL_URLS"))
	if len(droppedChannelURLs) > 0 {
		logger.Warn("ignoring release channel entries that are not http(s) URLs",
			"component", "updates", "dropped", droppedChannelURLs)
	}
	localChannel := releasechannel.New(releasechannel.Options{
		URLs:           channelURLs,
		CurrentVersion: func() string { return version },
	})
	var updateChecker httpapi.UpdateChecker = localChannel
	// Releases heard over NKN and the DHT go to whichever channel answers the
	// checks: this process's own, or the updater's when there is one.
	var releaseRelay httpapi.ReleaseRelay = channelRelay{channel: localChannel}
	var updateManager httpapi.UpdateManager
	if updaterURL := strings.TrimSpace(os.Getenv("MODEMDECK_UPDATER_URL")); updaterURL != "" {
		tokenFile := strings.TrimSpace(os.Getenv("MODEMDECK_UPDATER_TOKEN_FILE"))
		token, tokenErr := os.ReadFile(tokenFile)
		if tokenErr != nil {
			logger.Warn("automatic software updates unavailable", "component", "updates", "error", tokenErr)
		} else if client, clientErr := updaterclient.New(updaterclient.Options{
			BaseURL:        updaterURL,
			CurrentVersion: version,
			Token:          strings.TrimSpace(string(token)),
		}); clientErr != nil {
			logger.Warn("automatic software updates unavailable", "component", "updates", "error", clientErr)
		} else {
			updateChecker = client
			updateManager = client
			releaseRelay = client
		}
	}
	airsimGateway, err := airsimConfigFromEnvironment(logger, filepath.Dir(databasePath), settingsSecrets)
	if err != nil {
		// Optional: a bad port setting or an unreadable state file costs the
		// AirSIM pairing, never the gateway itself.
		logger.Warn("AirSIM compatibility unavailable", "component", "airsim", "error", err)
		airsimGateway = nil
	}
	api, err := httpapi.New(repository, httpapi.Options{
		ContactBackupDirectory: filepath.Join(filepath.Dir(databasePath), "backups", "contacts"),
		Communications:         communications,
		DeviceConfigurations:   communications,
		// The agent owns the WireGuard interface: this process runs with every
		// capability dropped and cannot create one.
		WireGuard: agent,
		// Same reason for the DHT: the libp2p host binds a socket, so it lives
		// in the agent. This line was MISSING, which meant api.dhtService was
		// nil in every production build and every DHT read answered
		// "unavailable" -- the feature could not run at all outside the
		// fixture, and nothing said so because "the agent does not offer this
		// capability" is a legitimate answer that looks identical.
		DHT: agent,
		// Call forwarding and call waiting go to the network over AT, which
		// only the agent can reach -- but they go through `communications`,
		// NOT the raw agent client, and that distinction is the whole bug this
		// line used to carry.
		//
		// The agent addresses lines by an ID derived from the hardware it can
		// see; this API addresses them by an ID derived from the SIM, so the
		// line survives being moved to another port. store.LineSummary
		// .EndpointID is the translation. Handing `agent` over directly
		// skipped it, so every supplementary-service query arrived under an ID
		// the agent had never heard of and was refused -- and the agent's
		// "all five queries failed" path reported that as the line not being
		// registered on a network. See internal/communication/call_services.go.
		CallServices:     communications,
		LineServices:     communications,
		CallPolicies:     communications,
		MessagePolicies:  communications,
		CallMedia:        callMedia,
		CallLeases:       callLeases,
		Recording:        recordings,
		Network:          networkRuntime,
		TelegramSettings: telegramSettings,
		TLSSettings:      tlsSettingsService{manager: tlsCertificates},
		CloudflareOriginTLS: &cloudflareOriginTLSService{
			manager:    cloudflareOriginTLS,
			cloudflare: cloudflareGateway,
			activate:   cloudflareOriginActivator,
		},
		MobilePairing:               cloudflareGateway,
		NasSimHubNodes:              nodes.service(),
		RustSimHubTransport:         rustFleet,
		RustSimHubUSB:               rustsimusb.New(dataDirectory),
		IOSCallTests:                applePushRuntime,
		WebPush:                     webPushRuntime,
		Direct:                      directRuntime,
		RTCConfiguration:            turnProvider,
		Authenticator:               authenticator,
		SecureCookies:               secureCookies,
		Logger:                      logger.With("component", "http"),
		DiagnosticLogs:              logBuffer,
		MessageEvents:               messageEvents,
		RuntimeEvents:               runtimeEvents,
		UpdateChecker:               updateChecker,
		UpdateManager:               updateManager,
		ReleaseRelay:                releaseRelay,
		ApplicationVersion:          version,
		SettingsSecrets:             settingsSecrets,
		AirSIM:                      airsimGateway,
		RustSimHubBluetoothConfig:   os.Getenv("MODEMDECK_RUSTSIMHUB_BT_CONFIG"),
		RustSimHubBluetoothProfiles: os.Getenv("MODEMDECK_RUSTSIMHUB_BT_PROFILES"),
		// The issuer's PUBLIC key. Certificates are verified against it and
		// nothing is signed here -- the private key never touches a gateway,
		// see internal/license/certificate.go.
		//
		// Compiled in, NOT read from the environment. It is the trust root of
		// the licensing scheme, so an operator who could set it could point
		// the gateway at a key pair they generated themselves and sign their
		// own certificates with cmd/licensegen, which ships in this
		// repository. The reasoning is in full on license.IssuerPublicKey, and
		// cmd/modemdeck/compose_env_test.go keeps it from drifting back.
		IssuerPublicKey: license.IssuerPublicKey,
	})
	if err != nil {
		_ = recordings.Close(context.Background())
		_ = mediaCore.Close(context.Background())
		_ = db.Close()
		return fmt.Errorf("create HTTP API: %w", err)
	}

	signals, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	api.StartScheduledSMS(signals)
	api.StartHub(signals, recordingsPath)
	api.StartHomeSIMForwarderWorker(signals)
	api.StartHomeSIMNKNWorker(signals)
	api.StartHomeSIMNKNOptionalServices(signals)
	// WireGuard and the DHT persist an enabled flag and, until this call
	// existed, acted on it only when someone saved the settings page. A reboot
	// left both down. See homesim_tunnel_lifecycle.go.
	api.StartHomeSIMTunnelRestore(signals)
	tlsMaintenanceDone := make(chan struct{})
	go func() {
		defer close(tlsMaintenanceDone)
		maintainTLSCertificates(signals, tlsCertificates, logger)
	}()
	var applePushDone chan struct{}
	if applePushRuntime != nil {
		applePushDone = make(chan struct{})
		applePushReady := make(chan struct{})
		go func() {
			defer close(applePushDone)
			applePushRuntime.RunReady(signals, applePushReady)
		}()
		<-applePushReady
	}
	directDone := make(chan struct{})
	go func() {
		defer close(directDone)
		directRuntime.Run(signals)
	}()
	webPushDone := make(chan struct{})
	go func() {
		defer close(webPushDone)
		webPushRuntime.Run(signals)
	}()
	nodesDone := make(chan struct{})
	go func() {
		defer close(nodesDone)
		nodes.run(signals, communications, logger)
	}()
	rustDone := make(chan struct{})
	go func() {
		defer close(rustDone)
		rustFleet.Run(signals, func(ctx context.Context) error { _, e := communications.Refresh(ctx); return e })
	}()
	syncDone := make(chan struct{})
	go func() {
		defer close(syncDone)
		communications.Run(signals, 30*time.Second, func(err error) {
			logger.Warn("hardware snapshot unavailable", "component", "communications", "error", err)
		})
	}()
	agentLogsDone := make(chan struct{})
	go func() {
		defer close(agentLogsDone)
		mirrorAgentDiagnosticLogs(
			signals,
			agent,
			logBuffer,
			logger.With("component", "diagnostics"),
		)
	}()
	callLeaseDone := make(chan struct{})
	go func() {
		defer close(callLeaseDone)
		callLeases.Run(signals)
	}()
	telegramDone := make(chan error, 1)
	go func() {
		telegramDone <- telegramRuntime.Run(signals)
	}()
	networkDone := make(chan error, 1)
	go func() {
		networkDone <- networkRuntime.Run(signals)
	}()
	simAutoUnlockDone := make(chan struct{})
	go func() {
		defer close(simAutoUnlockDone)
		api.RunSIMAutoUnlockSync(signals)
	}()
	airsimDone := make(chan struct{})
	go func() {
		defer close(airsimDone)
		runAirSIM(signals, airsimGateway, logger)
	}()
	sipDone := make(chan struct{})
	managedSIP := configureManagedSIP(signals, api, logger)
	go func() {
		defer close(sipDone)
		if managedSIP {
			<-signals.Done()
			api.CloseManagedSIP()
		} else {
			runSIP(signals, api, logger)
		}
	}()
	server := &http.Server{
		Addr:              listenAddress,
		Handler:           api,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       90 * time.Second,
	}
	serverErrors := make(chan error, 1)
	go func() {
		logger.Info(
			"ModemDeck HTTP origin started",
			"component",
			"http",
			"address",
			listenAddress,
		)
		serverErrors <- server.ListenAndServe()
	}()
	cloudflareDone := make(chan struct{})
	go func() {
		defer close(cloudflareDone)
		cloudflareGateway.Run(signals)
	}()

	var runErr error
	serverStopped := false
	telegramStopped := false
	networkStopped := false
	select {
	case <-signals.Done():
	case serveErr := <-serverErrors:
		serverStopped = true
		if !errors.Is(serveErr, http.ErrServerClosed) {
			runErr = fmt.Errorf("serve HTTP: %w", serveErr)
		}
	case telegramErr := <-telegramDone:
		telegramStopped = true
		if telegramErr != nil && !errors.Is(telegramErr, context.Canceled) {
			runErr = fmt.Errorf("run Telegram runtime: %w", telegramErr)
		}
	case networkErr := <-networkDone:
		networkStopped = true
		if networkErr != nil && !errors.Is(networkErr, context.Canceled) {
			runErr = fmt.Errorf("run network runtime: %w", networkErr)
		}
	}
	stop()
	if !serverStopped {
		shutdownContext, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		shutdownErr := server.Shutdown(shutdownContext)
		cancel()
		if shutdownErr != nil {
			_ = server.Close()
			runErr = errors.Join(runErr, fmt.Errorf("shut down HTTP server: %w", shutdownErr))
		}
		serveErr := <-serverErrors
		if !errors.Is(serveErr, http.ErrServerClosed) {
			runErr = errors.Join(runErr, fmt.Errorf("serve HTTP: %w", serveErr))
		}
	}
	<-syncDone
	<-nodesDone
	<-rustDone
	if applePushDone != nil {
		<-applePushDone
	}
	<-webPushDone
	<-directDone
	<-agentLogsDone
	<-callLeaseDone
	<-airsimDone
	<-sipDone
	<-tlsMaintenanceDone
	<-cloudflareDone
	if !telegramStopped {
		telegramErr := <-telegramDone
		if telegramErr != nil && !errors.Is(telegramErr, context.Canceled) {
			runErr = errors.Join(runErr, fmt.Errorf("stop Telegram runtime: %w", telegramErr))
		}
	}
	if !networkStopped {
		networkErr := <-networkDone
		if networkErr != nil && !errors.Is(networkErr, context.Canceled) {
			runErr = errors.Join(runErr, fmt.Errorf("stop network runtime: %w", networkErr))
		}
	}
	mediaCloseContext, mediaCloseCancel := context.WithTimeout(context.Background(), 5*time.Second)
	if err := recordings.Close(mediaCloseContext); err != nil {
		runErr = errors.Join(runErr, fmt.Errorf("close call recording service: %w", err))
	}
	if err := callMedia.Close(mediaCloseContext); err != nil {
		runErr = errors.Join(runErr, fmt.Errorf("close call media: %w", err))
	}
	mediaCloseCancel()
	if err := database.CloseWithTimeout(db, 5*time.Second); err != nil {
		runErr = errors.Join(runErr, err)
	}
	return runErr
}

func environmentOrDefault(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

func parseCommaSeparatedList(value string) []string {
	parts := strings.Split(value, ",")
	values := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			values = append(values, trimmed)
		}
	}
	return values
}

// parseMediaUDPPort reads the optional single-port ICE mux setting. Zero means
// "unset" and preserves the default ephemeral-port behaviour.
func parseMediaUDPPort(value string) (int, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return 0, nil
	}
	port, err := strconv.Atoi(trimmed)
	if err != nil {
		return 0, fmt.Errorf(
			"MODEMDECK_CALL_MEDIA_UDP_PORT %q is not a number: %w",
			trimmed,
			err,
		)
	}
	if port < 1 || port > 65535 {
		return 0, fmt.Errorf(
			"MODEMDECK_CALL_MEDIA_UDP_PORT %d is outside 1-65535",
			port,
		)
	}
	return port, nil
}

func maintainTLSCertificates(
	ctx context.Context,
	manager *tlsmanager.Manager,
	logger *slog.Logger,
) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if _, err := manager.TLSConfig().GetCertificate(nil); err != nil {
				logger.Warn(
					"Web TLS certificate maintenance failed",
					"component",
					"tls",
					"error",
					err,
				)
			}
		}
	}
}
