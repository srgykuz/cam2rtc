package main

import (
	"errors"
	"log"
	"sync"
	"time"

	"github.com/pion/webrtc/v4"
)

type videoCodec int

const (
	codecVP8 videoCodec = iota
	codecH264
)

type sdpType int

const (
	sdpOffer sdpType = iota
	sdpAnswer
)

type connection struct {
	id, idLog                 string
	peer                      *webrtc.PeerConnection
	onSDPReady                <-chan struct{}
	onRemoteConnected         <-chan struct{}
	onRemoteDisconnected      <-chan struct{}
	onSDPReadyClose           func()
	onRemoteConnectedClose    func()
	onRemoteDisconnectedClose func()
	handleSDPMu               *sync.Mutex
}

func newConnection(cfg webrtc.Configuration, id string) (connection, error) {
	peer, err := webrtc.NewPeerConnection(cfg)

	if err != nil {
		return connection{}, err
	}

	idLog := id

	if len(id) > 3 {
		idLog = id[len(id)-3:]
	}

	onOfferReady := make(chan struct{})
	onRemoteConnected := make(chan struct{})
	onRemoteDisconnected := make(chan struct{})

	onOfferReadyClose := sync.OnceFunc(func() { close(onOfferReady) })
	onRemoteConnectedClose := sync.OnceFunc(func() { close(onRemoteConnected) })
	onRemoteDisconnectedClose := sync.OnceFunc(func() { close(onRemoteDisconnected) })

	conn := connection{
		id:                        id,
		idLog:                     idLog,
		peer:                      peer,
		onSDPReady:                onOfferReady,
		onRemoteConnected:         onRemoteConnected,
		onRemoteDisconnected:      onRemoteDisconnected,
		onSDPReadyClose:           onOfferReadyClose,
		onRemoteConnectedClose:    onRemoteConnectedClose,
		onRemoteDisconnectedClose: onRemoteDisconnectedClose,
		handleSDPMu:               &sync.Mutex{},
	}

	peer.OnICECandidate(conn.onICECandidate)
	peer.OnICEConnectionStateChange(conn.onICEConnectionStateChange)
	peer.OnICEGatheringStateChange(conn.onICEGatheringStateChange)
	peer.OnConnectionStateChange(conn.onConnectionStateChange)
	peer.OnSignalingStateChange(conn.onSignalingStateChange)
	peer.OnNegotiationNeeded(conn.onNegotiationNeeded)

	conn.onTrack(nil)
	conn.onDataChannel(nil)

	log.Printf("%v: created", conn.idLog)

	return conn, nil
}

func (conn connection) Close() error {
	if conn.peer == nil {
		return nil
	}

	conn.onSDPReadyClose()
	conn.onRemoteConnectedClose()
	conn.onRemoteDisconnectedClose()

	if err := conn.peer.Close(); err != nil {
		return err
	}

	log.Printf("%v: closed", conn.idLog)

	return nil
}

func (conn connection) onICECandidate(cand *webrtc.ICECandidate) {
	if cand == nil {
		return
	}

	log.Printf("%v: new ICE candidate: %v", conn.idLog, cand.ToJSON().Candidate)
}

func (conn connection) onICEConnectionStateChange(state webrtc.ICEConnectionState) {
	log.Printf("%v: new ICE connection state: %v", conn.idLog, state.String())
}

func (conn connection) onICEGatheringStateChange(state webrtc.ICEGatheringState) {
	log.Printf("%v: new ICE gathering state: %v", conn.idLog, state.String())

	if state == webrtc.ICEGatheringStateComplete {
		conn.onSDPReadyClose()
	}
}

func (conn connection) onConnectionStateChange(state webrtc.PeerConnectionState) {
	log.Printf("%v: new connection state: %v", conn.idLog, state.String())

	connected := (state == webrtc.PeerConnectionStateConnected)
	disconnected := (state == webrtc.PeerConnectionStateDisconnected) ||
		(state == webrtc.PeerConnectionStateFailed) ||
		(state == webrtc.PeerConnectionStateClosed)

	if connected {
		conn.onRemoteConnectedClose()
	}

	if disconnected {
		conn.onRemoteDisconnectedClose()
	}
}

func (conn connection) onSignalingStateChange(state webrtc.SignalingState) {
	log.Printf("%v: new signaling state: %v", conn.idLog, state.String())
}

func (conn connection) onNegotiationNeeded() {
	log.Printf("%v: negotiation needed", conn.idLog)
}

func (conn connection) initSDP(t sdpType) error {
	var sdp webrtc.SessionDescription
	var err error

	if t == sdpOffer {
		sdp, err = conn.peer.CreateOffer(nil)
	} else {
		sdp, err = conn.peer.CreateAnswer(nil)
	}

	if err != nil {
		return err
	}

	if err := conn.peer.SetLocalDescription(sdp); err != nil {
		return err
	}

	go func() {
		<-time.After(5 * time.Second)
		conn.onSDPReadyClose()
	}()

	return nil
}

func (conn connection) handleSDP(sdp dataSDP) (dataSDP, error) {
	conn.handleSDPMu.Lock()
	defer conn.handleSDPMu.Unlock()

	sdpIsAnswer := (conn.peer.LocalDescription() != nil)
	var sdpType string

	if sdpIsAnswer {
		sdpType = "answer"
	} else {
		sdpType = "offer"
	}

	log.Printf("%v: got remote SDP (%v)", conn.idLog, sdpType)

	if err := conn.peer.SetRemoteDescription(sdp.Data); err != nil {
		return dataSDP{}, err
	}

	if sdpIsAnswer {
		return dataSDP{}, nil
	}

	if err := conn.initSDP(sdpAnswer); err != nil {
		return dataSDP{}, err
	}

	<-conn.onSDPReady

	data := dataSDP{
		Conn: conn.id,
		Data: *conn.peer.LocalDescription(),
	}
	log.Printf("%v: answer sent", conn.idLog)

	return data, nil
}

func (conn connection) sendSDP(addr string) error {
	sdp := conn.peer.LocalDescription()

	if sdp == nil {
		return errors.New("sdp is not initialized")
	}

	data := dataSDP{
		Conn: conn.id,
		Data: *sdp,
	}
	log.Printf("%v: offer sent", conn.idLog)

	answer, err := sendSDP(addr, data)

	if err != nil {
		return err
	}

	if answer.Conn != "" {
		if _, err = conn.handleSDP(answer); err != nil {
			return err
		}
	}

	return nil
}

func (conn connection) addReceiver(codec any) error {
	var err error

	switch codec.(type) {
	case videoCodec:
		_, err = conn.peer.AddTransceiverFromKind(webrtc.RTPCodecTypeVideo)
	default:
		return errors.New("unknown codec")
	}

	return err
}

func (conn connection) addTrack(codec videoCodec, id, streamID string) (*webrtc.TrackLocalStaticSample, *webrtc.RTPSender, error) {
	var cap webrtc.RTPCodecCapability

	switch codec {
	case codecVP8:
		cap.MimeType = webrtc.MimeTypeVP8
	case codecH264:
		cap.MimeType = webrtc.MimeTypeH264
	}

	track, err := webrtc.NewTrackLocalStaticSample(cap, id, streamID)

	if err != nil {
		return nil, nil, err
	}

	sender, err := conn.peer.AddTrack(track)

	if err != nil {
		return nil, nil, err
	}

	return track, sender, nil
}

func (conn connection) onTrack(f func(*webrtc.TrackRemote, *webrtc.RTPReceiver)) {
	conn.peer.OnTrack(func(tr *webrtc.TrackRemote, re *webrtc.RTPReceiver) {
		log.Printf("%v: new %v track: %v/%v", conn.idLog, tr.Kind().String(), tr.ID(), tr.StreamID())

		if f != nil {
			f(tr, re)
		}
	})
}

func (conn connection) onDataChannel(f func(*webrtc.DataChannel)) {
	conn.peer.OnDataChannel(func(dc *webrtc.DataChannel) {
		log.Printf("%v: new data channel: %v", conn.idLog, dc.Label())

		if f != nil {
			f(dc)
		}
	})
}
