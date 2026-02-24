package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"sync"

	"github.com/pion/webrtc/v4"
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

	var read io.ReadCloser
	var write io.WriteCloser
	closers := []io.Closer{}

	if len(cfg.flags.read) > 0 {
		in, err := openIn(cfg.flags.read)

		if err != nil {
			log.Fatal(err)
		}

		read = in
		closers = append(closers, in)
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
			if read != nil {
				track, sender, err := conn.addTrack(codecVP8, "test", "stream")

				if err != nil {
					log.Fatal(err)
				}

				runWG.Add(1)
				go func() {
					defer runWG.Done()

					<-conn.onRemoteConnected

					log.Printf("%v: streaming", conn.idLog)
					defer log.Printf("%v: done streaming", conn.idLog)

					if err := streamIVF(read, track); err != nil {
						log.Fatal(err)
					}
				}()

				runWG.Add(1)
				go func() {
					defer runWG.Done()

					if err := readRTCP(sender); err != nil {
						log.Fatal(err)
					}
				}()
			}

			if write != nil {
				if err := conn.addReceiver(codecVP8); err != nil {
					log.Fatal(err)
				}

				conn.onTrack(func(tr *webrtc.TrackRemote, re *webrtc.RTPReceiver) {
					log.Printf("%v: writing", conn.idLog)
					defer log.Printf("%v: done writing", conn.idLog)

					if err := writeIVF(write, tr); err != nil {
						log.Fatal(err)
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

			log.Printf("%v: streaming", conn.idLog)
			defer log.Printf("%v: done streaming", conn.idLog)

			if err := streamIVF(read, track); err != nil {
				log.Fatal(err)
			}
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

	runWG.Wait()
}
