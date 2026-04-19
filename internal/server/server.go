package server

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/miekg/dns"

	"dnsproxy/internal/fakeip"
	"dnsproxy/internal/resolver"
)

// Server is a combined UDP+TCP DNS listener.
type Server struct {
	Addr    string
	Engine  *resolver.Engine
	Logger  *slog.Logger
	UDPSize int

	udpServer *dns.Server
	tcpServer *dns.Server
	pool      *fakeip.Pool
	wg        sync.WaitGroup
}

// New creates a DNS server; pool is used for periodic expiry sweep when non-nil.
func New(addr string, eng *resolver.Engine, pool *fakeip.Pool, log *slog.Logger) *Server {
	if log == nil {
		log = slog.Default()
	}
	if eng == nil {
		panic("nil engine")
	}
	return &Server{Addr: addr, Engine: eng, Logger: log, UDPSize: 1232, pool: pool}
}

func (s *Server) handle(w dns.ResponseWriter, r *dns.Msg) {
	ctx, cancel := context.WithTimeout(context.Background(), s.Engine.Timeout+200*time.Millisecond)
	defer cancel()
	resp, err := s.Engine.Resolve(ctx, r)
	if err != nil {
		s.Logger.Error("resolve", "err", err)
		m := new(dns.Msg)
		m.SetReply(r)
		m.Rcode = dns.RcodeServerFailure
		resp = m
	}
	resp.Id = r.Id
	if err := w.WriteMsg(resp); err != nil {
		s.Logger.Debug("write response", "err", err)
	}
}

// Start launches UDP and TCP listeners (non-blocking; errors are logged).
func (s *Server) Start() {
	mux := dns.NewServeMux()
	mux.HandleFunc(".", s.handle)

	s.udpServer = &dns.Server{
		Addr:          s.Addr,
		Net:           "udp",
		Handler:       mux,
		UDPSize:       s.UDPSize,
		MsgAcceptFunc: dns.DefaultMsgAcceptFunc,
	}
	s.tcpServer = &dns.Server{
		Addr:    s.Addr,
		Net:     "tcp",
		Handler: mux,
	}

	s.wg.Add(2)
	go func() {
		defer s.wg.Done()
		if err := s.udpServer.ListenAndServe(); err != nil {
			s.Logger.Error("dns udp", "err", err)
		}
	}()
	go func() {
		defer s.wg.Done()
		if err := s.tcpServer.ListenAndServe(); err != nil {
			s.Logger.Error("dns tcp", "err", err)
		}
	}()

	if s.pool != nil {
		go s.gcLoop()
	}
}

func (s *Server) gcLoop() {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for range t.C {
		s.pool.RemoveExpired()
	}
}

// Stop shuts down listeners.
func (s *Server) Stop() error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var errs []error
	if s.udpServer != nil {
		if err := s.udpServer.ShutdownContext(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	if s.tcpServer != nil {
		if err := s.tcpServer.ShutdownContext(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	s.wg.Wait()
	if len(errs) > 0 {
		return errs[0]
	}
	return nil
}
