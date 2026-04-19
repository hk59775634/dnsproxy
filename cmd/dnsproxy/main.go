package main

import (
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"dnsproxy/internal/control"
	"dnsproxy/internal/fakeip"
	"dnsproxy/internal/geoip"
	"dnsproxy/internal/geosite"
	"dnsproxy/internal/resolver"
	"dnsproxy/internal/server"
)

func main() {
	listen := flag.String("listen", "127.0.0.1:5353", "DNS listen address (UDP+TCP)")
	upCN := flag.String("upstream-cn", "223.5.5.5:53", "Mainland DNS upstream host:port (UDP)")
	upOS := flag.String("upstream-os", "1.1.1.1:53", "Overseas DNS upstream host:port (UDP)")
	cnDat := flag.String("cn-dat", "", "Path to v2fly geoip cn.dat (required)")
	geositePath := flag.String("geosite", "", "Optional path to dlc.dat for geosite:cn tagging")
	geositeTag := flag.String("geosite-tag", "cn", "GeoSite list name inside dlc.dat")
	geositeBoost := flag.Bool("geosite-boost", true, "When geosite is loaded: if domain matches list and CN upstream returns A/AAAA, prefer CN (covers IPs missing from cn.dat)")
	timeout := flag.Duration("timeout", 3*time.Second, "Per-upstream query timeout")
	fakeIP := flag.Bool("fake-ip", false, "Return fake addresses and keep a fake→real mapping table")
	controlAddr := flag.String("control", "", "Optional HTTP control bind (e.g. 127.0.0.1:8053)")
	logLevel := flag.String("log-level", "info", "debug|info|warn|error")
	flag.Parse()

	if *cnDat == "" {
		slog.Error("missing --cn-dat")
		flag.Usage()
		os.Exit(2)
	}

	var lvl slog.Level
	switch *logLevel {
	case "debug":
		lvl = slog.LevelDebug
	case "warn":
		lvl = slog.LevelWarn
	case "error":
		lvl = slog.LevelError
	default:
		lvl = slog.LevelInfo
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: lvl}))

	matcher, err := geoip.LoadCNDat(*cnDat)
	if err != nil {
		log.Error("load cn.dat", "err", err)
		os.Exit(1)
	}

	var gs *geosite.Matcher
	if *geositePath != "" {
		gs, err = geosite.LoadList(*geositePath, *geositeTag)
		if err != nil {
			log.Error("load geosite", "err", err)
			os.Exit(1)
		}
	}

	var pool *fakeip.Pool
	if *fakeIP {
		pool = fakeip.New()
	}

	eng := &resolver.Engine{
		CN:             *upCN,
		OS:             *upOS,
		Timeout:        *timeout,
		Matcher:        matcher,
		Geosite:        gs,
		GeositeBoost:   gs != nil && *geositeBoost,
		Fake:           pool,
		FakeMode:       *fakeIP,
	}

	srv := server.New(*listen, eng, pool, log)
	srv.Start()

	var ctl *control.HTTPServer
	if *controlAddr != "" {
		ctl = &control.HTTPServer{Addr: *controlAddr, Pool: pool, Logger: log}
		if err := ctl.Start(); err != nil {
			log.Error("control server", "err", err)
			os.Exit(1)
		}
	}

	log.Info("dnsproxy listening", "addr", *listen, "fake_ip", *fakeIP, "control", *controlAddr)

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	<-sig

	_ = srv.Stop()
	if ctl != nil {
		_ = ctl.Stop()
	}
	log.Info("shutdown complete")
}
