package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"sync"

	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"
)

func main() {
	initLog()
	cfg := newConfig()
	sig := initSignaling(cfg.webrtc)

	if err := checkConfig(cfg); err != nil {
		log.Fatal(err)
	}

	runCtx, runCancel := context.WithCancel(context.Background())
	var runWG sync.WaitGroup
	var runMu sync.Mutex

	var write io.WriteCloser
	closers := []io.Closer{}
	samples := make(chan media.Sample, 100)
	tracks := []*webrtc.TrackLocalStaticSample{}

	if len(cfg.flags.read) > 0 {
		in, err := openIn(cfg.flags.read)

		if err != nil {
			log.Fatal(err)
		}

		closers = append(closers, in)

		runWG.Add(1)
		go func() {
			defer runWG.Done()

			if err := readIVF(in, samples); err != nil {
				log.Fatal(err)
			}
		}()

		runWG.Add(1)
		go func() {
			defer runWG.Done()

			for s := range samples {
				out := []*webrtc.TrackLocalStaticSample{}

				runMu.Lock()

				for _, t := range tracks {
					if t.Kind() == webrtc.RTPCodecTypeVideo {
						out = append(out, t)
					}
				}

				runMu.Unlock()

				for _, t := range out {
					if err := writeIVF(t, s); err != nil {
						log.Fatal(err)
					}
				}
			}
		}()
	}

	if len(cfg.flags.write) > 0 {
		out, err := openOut(cfg.flags.write)

		if err != nil {
			log.Fatal(err)
		}

		write = out
		closers = append(closers, out)
	}

	if len(cfg.flags.local) > 0 {
		runWG.Add(1)
		go func() {
			defer runWG.Done()

			log.Printf("listening at %v", cfg.flags.local)

			if err := listenSignaling(runCtx, cfg.flags.local); err != nil {
				log.Fatal(err)
			}
		}()

		sig.onConnection(func(conn connection) {
			if len(cfg.flags.read) > 0 {
				track, sender, err := conn.addTrack(codecVP8, "test", "stream")

				if err != nil {
					log.Fatal(err)
				}

				runWG.Add(1)
				go func() {
					defer runWG.Done()

					<-conn.onRemoteConnected

					runMu.Lock()
					tracks = append(tracks, track)
					runMu.Unlock()
				}()

				runWG.Add(1)
				go func() {
					defer runWG.Done()

					if err := readRTCP(sender); err != nil {
						log.Fatal(err)
					}
				}()
			}

			if len(cfg.flags.write) > 0 {
				if err := conn.addReceiver(codecVP8); err != nil {
					log.Fatal(err)
				}

				conn.onTrack(func(tr *webrtc.TrackRemote, re *webrtc.RTPReceiver) {
					if tr.Kind() == webrtc.RTPCodecTypeVideo {
						if err := saveIVF(write, tr); err != nil {
							log.Fatal(err)
						}
					}
				})
			}
		})
	}

	if len(cfg.flags.remote) > 0 {
		conn, err := newConnection(cfg.webrtc, newID())

		if err != nil {
			log.Fatal(err)
		}

		track, sender, err := conn.addTrack(codecVP8, "test", "stream")

		if err != nil {
			log.Fatal(err)
		}

		sig.setConnection(conn.id, conn)

		runWG.Add(1)
		go func() {
			defer runWG.Done()

			<-conn.onRemoteConnected

			runMu.Lock()
			tracks = append(tracks, track)
			runMu.Unlock()
		}()

		runWG.Add(1)
		go func() {
			defer runWG.Done()

			if err := readRTCP(sender); err != nil {
				log.Fatal(err)
			}
		}()

		if err := conn.initSDP(sdpOffer); err != nil {
			log.Fatal(err)
		}

		<-conn.onSDPReady

		if err := conn.sendSDP(cfg.flags.remote); err != nil {
			log.Fatal(err)
		}
	}

	waitSIGINT(runCtx)
	runCancel()

	fmt.Println()
	log.Println("terminating...")

	for _, conn := range sig.allConnections() {
		if err := conn.Close(); err != nil {
			log.Print(err)
		}
	}

	for _, closer := range closers {
		if err := closer.Close(); err != nil {
			log.Print(err)
		}
	}

	close(samples)

	runWG.Wait()
}
