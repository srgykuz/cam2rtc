package main

import (
	"context"
	"fmt"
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

	if len(cfg.flags.local) > 0 {
		runWG.Add(1)
		go func() {
			defer runWG.Done()

			log.Printf("listening at %v", cfg.flags.local)

			if err := listenSignaling(runCtx, cfg.flags.local); err != nil {
				log.Fatal(err)
			}
		}()
	}

	if len(cfg.flags.write) > 0 {
		out, err := openOut(cfg.flags.write)

		if err != nil {
			log.Fatal(err)
		}

		defer out.Close()

		sig.onConnection(func(conn connection) {
			if err := conn.addReceiver(codecVP8); err != nil {
				log.Fatal(err)
			}

			conn.onTrack(func(tr *webrtc.TrackRemote, re *webrtc.RTPReceiver) {
				if err := saveIVF(out, tr); err != nil {
					log.Fatal(err)
				}
			})
		})
	}

	if len(cfg.flags.read) > 0 {
		in, err := openIn(cfg.flags.read)

		if err != nil {
			log.Fatal(err)
		}

		defer in.Close()

		conn, err := newConnection(cfg.webrtc, newID())

		if err != nil {
			log.Fatal(err)
		}

		sig.setConnection(conn.id, conn)
		track, sender, err := conn.addTrack(codecVP8, "test", "stream")

		if err != nil {
			log.Fatal(err)
		}

		// runWG.Add(1)
		go func() {
			// defer runWG.Done()

			if err := readRTCP(sender); err != nil {
				log.Fatal(err)
			}
		}()

		// runWG.Add(1)
		go func() {
			// defer runWG.Done()

			<-conn.onRemoteConnected

			log.Printf("%v: stream start", conn.idLog)
			defer log.Printf("%v: stream stop", conn.idLog)

			if err := streamIVF(in, track); err != nil {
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
		conn.Close()
	}

	runWG.Wait()
}
