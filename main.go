package main

import (
	"context"
	"fmt"
	"log"
	"sync"
)

func main() {
	initLog()
	cfg := newConfig()
	sig := initSignaling()

	if err := checkConfig(cfg); err != nil {
		log.Fatal(err)
	}

	runCtx, runCancel := context.WithCancel(context.Background())
	var runWG sync.WaitGroup

	runWG.Add(1)
	go func() {
		defer runWG.Done()

		log.Printf("listening at %v", cfg.flags.local)

		if err := listenSignaling(runCtx, cfg.flags.local); err != nil {
			log.Fatal(err)
		}
	}()

	runWG.Add(1)
	go func() {
		defer runWG.Done()

		if err := handleSignaling(runCtx, cfg, sig); err != nil {
			log.Fatal(err)
		}
	}()

	if len(cfg.flags.write) > 0 {
		out, err := openOut(cfg.flags.write)

		if err != nil {
			log.Fatal(err)
		}

		defer out.Close()

		sig.onNewConnection(func(conn connection) {
			if err := conn.addTransceiverVideo(); err != nil {
				log.Fatal(err)
			}

			track, _ := conn.waitTrack()

			if err := saveH264(out, track); err != nil {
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

		conn, err := openConnection(cfg.webrtc, newID(), cfg.flags.local, cfg.flags.remote)

		if err != nil {
			log.Fatal(err)
		}

		setConnection(conn.id, conn)
		track, sender, err := conn.addTrackH264("video", "test")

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

			if err := streamH264(in, track); err != nil {
				log.Fatal(err)
			}
		}()

		if err := conn.sendOffer(); err != nil {
			log.Fatal(err)
		}
	}

	waitSIGINT(runCtx)
	runCancel()

	fmt.Println()
	log.Println("terminating...")

	for _, conn := range getConnections() {
		conn.Close()
	}

	runWG.Wait()
}
