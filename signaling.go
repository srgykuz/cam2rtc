package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/pion/webrtc/v4"
)

type signaling struct {
	ice                    chan signalingICE
	sdp                    chan signalingSDP
	onNewConnectionHandler func(connection)
}

func (sig *signaling) onNewConnection(f func(connection)) {
	sig.onNewConnectionHandler = f
}

type signalingICE struct {
	ConnID  string                  `json:"connID"`
	ReplyTo string                  `json:"replyTo"`
	Data    webrtc.ICECandidateInit `json:"data"`
}

type signalingSDP struct {
	ConnID  string                    `json:"connID"`
	ReplyTo string                    `json:"replyTo"`
	Data    webrtc.SessionDescription `json:"data"`
}

func initSignaling() signaling {
	sig := signaling{
		ice: make(chan signalingICE, 100),
		sdp: make(chan signalingSDP, 100),
	}

	http.HandleFunc("/ice", func(w http.ResponseWriter, r *http.Request) {
		if err := iceHandler(w, r, sig); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(err.Error()))
		}
	})
	http.HandleFunc("/sdp", func(w http.ResponseWriter, r *http.Request) {
		if err := sdpHandler(w, r, sig); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(err.Error()))
		}
	})

	http.DefaultClient.Timeout = 10 * time.Second

	return sig
}

func listenSignaling(ctx context.Context, addr string) error {
	server := &http.Server{
		Addr:         addr,
		Handler:      nil,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  10 * time.Second,
	}

	go func() {
		<-ctx.Done()
		server.Close()
	}()

	if err := server.ListenAndServe(); err != http.ErrServerClosed {
		return err
	}

	return nil
}

func iceHandler(w http.ResponseWriter, r *http.Request, sig signaling) error {
	if ct := r.Header.Get("Content-Type"); ct != "text/plain" {
		return fmt.Errorf("invalid content type: %v", ct)
	}

	payload, err := base64Decode(r.Body)

	if err != nil {
		return err
	}

	var data signalingICE

	if err := json.Unmarshal(payload, &data); err != nil {
		return err
	}

	select {
	case sig.ice <- data:
	default:
		log.Fatal("buffer exhaustion")
	}

	w.WriteHeader(http.StatusOK)

	return nil
}

func sdpHandler(w http.ResponseWriter, r *http.Request, sig signaling) error {
	if ct := r.Header.Get("Content-Type"); ct != "text/plain" {
		return fmt.Errorf("invalid content type: %v", ct)
	}

	payload, err := base64Decode(r.Body)

	if err != nil {
		return err
	}

	var data signalingSDP

	if err := json.Unmarshal(payload, &data); err != nil {
		return err
	}

	select {
	case sig.sdp <- data:
	default:
		log.Fatal("buffer exhaustion")
	}

	w.WriteHeader(http.StatusOK)

	return nil
}

func base64Encode(b []byte) io.Reader {
	encoded := make([]byte, base64.StdEncoding.EncodedLen(len(b)))

	base64.StdEncoding.Encode(encoded, b)

	return bytes.NewReader(encoded)
}

func base64Decode(r io.Reader) ([]byte, error) {
	data, err := io.ReadAll(r)

	if err != nil {
		return nil, err
	}

	decoded := make([]byte, base64.StdEncoding.DecodedLen(len(data)))
	n, err := base64.StdEncoding.Decode(decoded, data)

	if err != nil {
		return nil, err
	}

	return decoded[:n], nil
}

func sendICE(addr string, data signalingICE) error {
	payload, err := json.Marshal(data)

	if err != nil {
		return err
	}

	body := base64Encode(payload)
	uri := fmt.Sprintf("http://%v/ice", addr)
	resp, err := http.Post(uri, "text/plain", body)

	if err != nil {
		return err
	}

	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		msg, err := io.ReadAll(resp.Body)

		if err != nil {
			return err
		}

		return fmt.Errorf("HTTP %v: %v", resp.StatusCode, msg)
	}

	return nil
}

func sendSDP(addr string, data signalingSDP) error {
	payload, err := json.Marshal(data)

	if err != nil {
		return err
	}

	body := base64Encode(payload)
	uri := fmt.Sprintf("http://%v/sdp", addr)
	resp, err := http.Post(uri, "text/plain", body)

	if err != nil {
		return err
	}

	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		msg, err := io.ReadAll(resp.Body)

		if err != nil {
			return err
		}

		return fmt.Errorf("HTTP %v: %v", resp.StatusCode, msg)
	}

	return nil
}

var connections map[string]connection = map[string]connection{}
var connectionsMu sync.Mutex

func getConnection(id string) (connection, bool) {
	connectionsMu.Lock()
	defer connectionsMu.Unlock()

	conn, exists := connections[id]

	return conn, exists
}

func setConnection(id string, conn connection) {
	connectionsMu.Lock()
	defer connectionsMu.Unlock()

	connections[id] = conn
}

func getConnections() []connection {
	connectionsMu.Lock()
	defer connectionsMu.Unlock()

	conns := make([]connection, 0, len(connections))

	for _, conn := range connections {
		conns = append(conns, conn)
	}

	return conns
}

func handleSignaling(ctx context.Context, cfg config, sig signaling) error {
	for {
		var err error
		var ice signalingICE
		var sdp signalingSDP

		select {
		case <-ctx.Done():
			return nil
		case ice = <-sig.ice:
		case sdp = <-sig.sdp:
		}

		var connID, replyTo string

		if ice.ConnID != "" {
			connID = ice.ConnID
			replyTo = ice.ReplyTo
		} else if sdp.ConnID != "" {
			connID = sdp.ConnID
			replyTo = sdp.ReplyTo
		}

		if connID == "" {
			return errors.New("empty connection id")
		}

		conn, exists := getConnection(connID)

		if !exists {
			conn, err = openConnection(cfg.webrtc, connID, cfg.flags.local, replyTo)

			if err != nil {
				return err
			}

			setConnection(conn.id, conn)

			if sig.onNewConnectionHandler != nil {
				go sig.onNewConnectionHandler(conn)
			}
		}

		if ice.ConnID != "" {
			err = conn.handleICE(ice)
		} else if sdp.ConnID != "" {
			err = conn.handleSDP(sdp)
		}

		if err != nil {
			return err
		}
	}
}
