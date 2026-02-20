package main

import (
	"context"
	"fmt"
	"log"
	"sync"
	"time"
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
			if err := conn.addTransceiverVideo(); err != nil {
				log.Fatal(err)
			}

			track, _ := conn.waitTrack()

			if err := saveIVF(out, track); err != nil {
				log.Fatal(err)
			}
		})
	}

	if len(cfg.flags.read) > 0 {
		in, err := openIn(cfg.flags.read)

		if err != nil {
			log.Fatal(err)
		}

		defer in.Close()

		conn, err := openConnection(cfg.webrtc, newID())

		if err != nil {
			log.Fatal(err)
		}

		sig.setConnection(conn.id, conn)
		track, sender, err := conn.addTrackIVF("video", "test")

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

			<-conn.onConnected.Done()

			log.Printf("%v: stream start", conn.idS)
			defer log.Printf("%v: stream stop", conn.idS)

			if err := streamIVF(in, track); err != nil {
				log.Fatal(err)
			}
		}()

		if err := conn.startICEGathering(); err != nil {
			log.Fatal(err)
		}

		select {
		case <-time.After(5 * time.Second):
		case <-conn.iceCompleted.Done():
		}

		if err := conn.sendOffer(cfg.flags.remote); err != nil {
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
