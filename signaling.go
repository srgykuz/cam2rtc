package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/pion/webrtc/v4"
)

type signaling struct {
	onNewConnectionHandler func(connection)
}

func (sig *signaling) onNewConnection(f func(connection)) {
	sig.onNewConnectionHandler = f
}

type signalingSDP struct {
	ConnID string                    `json:"connID"`
	Data   webrtc.SessionDescription `json:"data"`
}

func initSignaling(cfg config) *signaling {
	sig := &signaling{}

	http.HandleFunc("/sdp", func(w http.ResponseWriter, r *http.Request) {
		if err := sdpHandler(w, r, cfg, sig); err != nil {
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

func bodyHandler(r *http.Request, v any) error {
	if ct := r.Header.Get("Content-Type"); ct != "application/json" {
		return fmt.Errorf("unsupported content type: %v", ct)
	}

	payload, err := io.ReadAll(r.Body)

	if err != nil {
		return err
	}

	if err := json.Unmarshal(payload, v); err != nil {
		return err
	}

	return nil
}

func sdpHandler(w http.ResponseWriter, r *http.Request, cfg config, sig *signaling) error {
	var data signalingSDP

	if err := bodyHandler(r, &data); err != nil {
		return err
	}

	conn, err := connHandler(data.ConnID, cfg, sig)

	if err != nil {
		return err
	}

	answer, err := conn.handleSDP(data)

	if err != nil {
		return err
	}

	if answer.ConnID == "" {
		w.WriteHeader(http.StatusOK)
	} else {
		payload, err := json.Marshal(answer)

		if err != nil {
			return err
		}

		w.WriteHeader(http.StatusCreated)
		w.Write(payload)
	}

	return nil
}

func sendSDP(addr string, data signalingSDP) (signalingSDP, error) {
	payload, err := json.Marshal(data)

	if err != nil {
		return signalingSDP{}, err
	}

	body := bytes.NewReader(payload)
	uri := fmt.Sprintf("http://%v/sdp", addr)
	resp, err := http.Post(uri, "application/json", body)

	if err != nil {
		return signalingSDP{}, err
	}

	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		msg, err := io.ReadAll(resp.Body)

		if err != nil {
			return signalingSDP{}, err
		}

		return signalingSDP{}, fmt.Errorf("HTTP %v: %v", resp.StatusCode, msg)
	}

	if resp.StatusCode == http.StatusCreated {
		result, err := io.ReadAll(resp.Body)

		if err != nil {
			return signalingSDP{}, err
		}

		var answer signalingSDP

		if err := json.Unmarshal(result, &answer); err != nil {
			return signalingSDP{}, err
		}

		return answer, nil
	}

	return signalingSDP{}, nil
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

func connHandler(connID string, cfg config, sig *signaling) (connection, error) {
	if connID == "" {
		return connection{}, errors.New("empty connection id")
	}

	conn, exists := getConnection(connID)
	var err error

	if !exists {
		conn, err = openConnection(cfg.webrtc, connID)

		if err != nil {
			return connection{}, err
		}

		setConnection(conn.id, conn)

		if sig.onNewConnectionHandler != nil {
			go sig.onNewConnectionHandler(conn)
		}
	}

	return conn, nil
}
