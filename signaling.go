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
	cfg                 webrtc.Configuration
	fieldsMu            sync.Mutex
	connHandlerMu       sync.Mutex
	onConnectionHandler func(connection)
	connections         map[string]connection
}

func (sig *signaling) onConnection(f func(connection)) {
	sig.fieldsMu.Lock()
	defer sig.fieldsMu.Unlock()

	sig.onConnectionHandler = f
}

func (sig *signaling) getConnection(id string) (connection, bool) {
	sig.fieldsMu.Lock()
	defer sig.fieldsMu.Unlock()

	conn, exists := sig.connections[id]

	return conn, exists
}

func (sig *signaling) setConnection(id string, conn connection) {
	sig.fieldsMu.Lock()
	defer sig.fieldsMu.Unlock()

	sig.connections[id] = conn
}

func (sig *signaling) allConnections() []connection {
	sig.fieldsMu.Lock()
	defer sig.fieldsMu.Unlock()

	conns := make([]connection, 0, len(sig.connections))

	for _, conn := range sig.connections {
		conns = append(conns, conn)
	}

	return conns
}

func (sig *signaling) bodyHandler(r *http.Request, v data) error {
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

	if err := v.check(); err != nil {
		return err
	}

	return nil
}

func (sig *signaling) connHandler(id string) (connection, error) {
	sig.connHandlerMu.Lock()
	defer sig.connHandlerMu.Unlock()

	conn, exists := sig.getConnection(id)

	if exists {
		return conn, nil
	}

	var err error
	conn, err = newConnection(sig.cfg, id)

	if err != nil {
		return connection{}, err
	}

	sig.setConnection(conn.id, conn)

	if sig.onConnectionHandler != nil {
		done := make(chan struct{})

		go func() {
			defer close(done)
			sig.onConnectionHandler(conn)
		}()

		select {
		case <-done:
		case <-time.After(5 * time.Second):
			panic("onConnection must not be long-running")
		}
	}

	return conn, nil
}

func (sig *signaling) sdpHandler(w http.ResponseWriter, r *http.Request) error {
	var data dataSDP

	if err := sig.bodyHandler(r, &data); err != nil {
		return err
	}

	conn, err := sig.connHandler(data.Conn)

	if err != nil {
		return err
	}

	answer, err := conn.handleSDP(data)

	if err != nil {
		return err
	}

	if answer.Conn == "" {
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

type data interface {
	check() error
}

type dataSDP struct {
	User string                    `json:"user"`
	Conn string                    `json:"conn"`
	Data webrtc.SessionDescription `json:"data"`
}

func (data dataSDP) check() error {
	if data.Conn == "" {
		return errors.New("conn is empty")
	}

	return nil
}

func initSignaling(cfg webrtc.Configuration) *signaling {
	sig := &signaling{
		cfg:                 cfg,
		fieldsMu:            sync.Mutex{},
		connHandlerMu:       sync.Mutex{},
		onConnectionHandler: nil,
		connections:         map[string]connection{},
	}

	http.HandleFunc("/sdp", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Access-Control-Allow-Origin", "*")
		w.Header().Add("Access-Control-Allow-Methods", "*")
		w.Header().Add("Access-Control-Allow-Headers", "*")

		if r.Method == http.MethodOptions {
			return
		}

		if err := sig.sdpHandler(w, r); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			w.Header().Add("Content-Type", "text/plain")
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

func sendSDP(addr string, data dataSDP) (dataSDP, error) {
	payload, err := json.Marshal(data)

	if err != nil {
		return dataSDP{}, err
	}

	body := bytes.NewReader(payload)
	uri := fmt.Sprintf("http://%v/sdp", addr)
	resp, err := http.Post(uri, "application/json", body)

	if err != nil {
		return dataSDP{}, err
	}

	defer resp.Body.Close()

	result, err := io.ReadAll(resp.Body)

	if err != nil {
		return dataSDP{}, err
	}

	if resp.StatusCode >= 400 {
		return dataSDP{}, fmt.Errorf("HTTP %v: %v", resp.StatusCode, string(result))
	}

	if resp.StatusCode == http.StatusCreated {
		var answer dataSDP

		if err := json.Unmarshal(result, &answer); err != nil {
			return dataSDP{}, err
		}

		return answer, nil
	}

	return dataSDP{}, nil
}
