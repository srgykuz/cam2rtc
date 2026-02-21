package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/google/uuid"
	"github.com/pion/webrtc/v4"
)

type config struct {
	flags  configFlags
	webrtc webrtc.Configuration
}

type configFlags struct {
	local, remote string
	read, write   string
}

func newConfig() config {
	local := flag.String("local", "", "Address in the ip:port form at which this peer is reachable by the remote peer")
	remote := flag.String("remote", "", "Address in the ip:port form at which the remote peer is reachable by this peer")
	read := flag.String("read", "", "Path to a file to read from")
	write := flag.String("write", "", "Path to a file to write to")

	flag.Parse()

	cfg := config{
		flags: configFlags{
			local:  *local,
			remote: *remote,
			read:   *read,
			write:  *write,
		},
		webrtc: webrtc.Configuration{
			ICEServers: []webrtc.ICEServer{
				{
					URLs: []string{"stun:stun.l.google.com:19302"},
				},
			},
		},
	}

	return cfg
}

func checkConfig(cfg config) error {
	if cfg.flags.local == "" && cfg.flags.remote == "" {
		return errors.New("at least one, local or remote, is required")
	}

	if cfg.flags.read == "" && cfg.flags.write == "" {
		return errors.New("at least one, read or write, is required")
	}

	return nil
}

func newID() string {
	return uuid.New().String()
}

func initLog() {
	log.SetFlags(log.Ldate | log.Ltime | log.Lmicroseconds | log.Lshortfile)
}

func waitSIGINT(ctx context.Context) {
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGINT)

	select {
	case <-ctx.Done():
	case <-ch:
	}
}

func openIn(name string) (io.ReadCloser, error) {
	if name == "" || name == "-" {
		return os.Stdin, nil
	}

	return os.Open(name)
}

func openOut(name string) (io.WriteCloser, error) {
	if name == "" || name == "-" {
		return os.Stdout, nil
	}

	return os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0644)
}
