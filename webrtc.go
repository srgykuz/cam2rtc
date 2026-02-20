package main

import (
	"context"
	"errors"
	"log"

	"github.com/pion/webrtc/v4"
)

type connection struct {
	id, idS              string
	peer                 *webrtc.PeerConnection
	iceCompleted         context.Context
	iceCompletedCancel   context.CancelFunc
	onConnected          context.Context
	onConnectedCancel    context.CancelFunc
	onDisconnected       context.Context
	onDisconnectedCancel context.CancelFunc
}

func openConnection(cfg webrtc.Configuration, id string) (connection, error) {
	peer, err := webrtc.NewPeerConnection(cfg)

	if err != nil {
		return connection{}, err
	}

	iceCompleted, iceCompletedCancel := context.WithCancel(context.Background())
	onConnected, onConnectedCancel := context.WithCancel(context.Background())
	onDisconnected, onDisconnectedCancel := context.WithCancel(context.Background())

	idShort := id

	if len(id) >= 4 {
		idShort = id[len(id)-4:]
	}

	conn := connection{
		id:                   id,
		idS:                  idShort,
		peer:                 peer,
		iceCompleted:         iceCompleted,
		iceCompletedCancel:   iceCompletedCancel,
		onConnected:          onConnected,
		onConnectedCancel:    onConnectedCancel,
		onDisconnected:       onDisconnected,
		onDisconnectedCancel: onDisconnectedCancel,
	}

	peer.OnICECandidate(conn.onICECandidate)
	peer.OnICEConnectionStateChange(conn.onICEConnectionStateChange)
	peer.OnConnectionStateChange(conn.onConnectionStateChange)
	peer.OnTrack(conn.onTrack)

	log.Printf("%v: opened", conn.idS)

	return conn, nil
}

func (conn connection) Close() error {
	if conn.iceCompletedCancel != nil {
		conn.iceCompletedCancel()
	}

	if conn.onConnectedCancel != nil {
		conn.onConnectedCancel()
	}

	if conn.onDisconnectedCancel != nil {
		conn.onDisconnectedCancel()
	}

	if conn.peer != nil {
		if err := conn.peer.Close(); err != nil {
			return err
		}
	}

	log.Printf("%v: closed", conn.idS)

	return nil
}

func (conn connection) onICECandidate(cand *webrtc.ICECandidate) {
	if cand == nil {
		conn.iceCompletedCancel()
		return
	}

	log.Printf("%v: got local ICE: %v", conn.idS, cand.ToJSON().Candidate)
}

func (conn connection) onICEConnectionStateChange(state webrtc.ICEConnectionState) {
	log.Printf("%v: new ICE state: %v", conn.idS, state.String())

	if state == webrtc.ICEConnectionStateConnected {
		conn.onConnectedCancel()
	}
}

func (conn connection) onConnectionStateChange(state webrtc.PeerConnectionState) {
	log.Printf("%v: new conn state: %v", conn.idS, state.String())

	disconnected := (state == webrtc.PeerConnectionStateDisconnected) ||
		(state == webrtc.PeerConnectionStateFailed) ||
		(state == webrtc.PeerConnectionStateClosed)

	if disconnected {
		conn.onDisconnectedCancel()
	}
}

func (conn connection) onTrack(tr *webrtc.TrackRemote, rec *webrtc.RTPReceiver) {
	log.Printf("%v: new track: %v %v %v", conn.idS, tr.ID(), tr.StreamID(), tr.Kind().String())
}

func (conn connection) handleSDP(sdp signalingSDP) (signalingSDP, error) {
	log.Printf("%v: got remote SDP", conn.idS)

	if err := conn.peer.SetRemoteDescription(sdp.Data); err != nil {
		return signalingSDP{}, err
	}

	if conn.peer.LocalDescription() != nil {
		return signalingSDP{}, nil
	}

	answer, err := conn.peer.CreateAnswer(nil)

	if err != nil {
		return signalingSDP{}, err
	}

	data := signalingSDP{
		ConnID: conn.id,
		Data:   answer,
	}

	if err := conn.peer.SetLocalDescription(answer); err != nil {
		return signalingSDP{}, err
	}

	log.Printf("%v: answer sent", conn.idS)

	return data, nil
}

func (conn connection) startICEGathering() error {
	offer, err := conn.peer.CreateOffer(nil)

	if err != nil {
		return err
	}

	if err := conn.peer.SetLocalDescription(offer); err != nil {
		return err
	}

	return nil
}

func (conn connection) sendOffer(addr string) error {
	offer := conn.peer.LocalDescription()

	if offer == nil {
		return errors.New("offer is nil")
	}

	data := signalingSDP{
		ConnID: conn.id,
		Data:   *offer,
	}
	answer, err := sendSDP(addr, data)

	log.Printf("%v: offer sent", conn.idS)

	if err != nil {
		return err
	}

	if answer.ConnID != "" {
		_, err = conn.handleSDP(answer)

		if err != nil {
			return err
		}
	}

	return nil
}

func (conn connection) addTrackH264(id, streamID string) (*webrtc.TrackLocalStaticSample, *webrtc.RTPSender, error) {
	codec := webrtc.RTPCodecCapability{
		MimeType: webrtc.MimeTypeH264,
	}
	track, err := webrtc.NewTrackLocalStaticSample(codec, id, streamID)

	if err != nil {
		return nil, nil, err
	}

	sender, err := conn.peer.AddTrack(track)

	if err != nil {
		return nil, nil, err
	}

	return track, sender, nil
}

func (conn connection) addTrackIVF(id, streamID string) (*webrtc.TrackLocalStaticSample, *webrtc.RTPSender, error) {
	codec := webrtc.RTPCodecCapability{
		MimeType: webrtc.MimeTypeVP8,
	}
	track, err := webrtc.NewTrackLocalStaticSample(codec, id, streamID)

	if err != nil {
		return nil, nil, err
	}

	sender, err := conn.peer.AddTrack(track)

	if err != nil {
		return nil, nil, err
	}

	return track, sender, nil
}

func (conn connection) waitTrack() (*webrtc.TrackRemote, *webrtc.RTPReceiver) {
	var tr *webrtc.TrackRemote
	var rec *webrtc.RTPReceiver
	ctx, cancel := context.WithCancel(context.Background())

	conn.peer.OnTrack(func(t *webrtc.TrackRemote, r *webrtc.RTPReceiver) {
		tr = t
		rec = r
		cancel()
	})

	<-ctx.Done()

	return tr, rec
}

func (conn connection) addTransceiverVideo() error {
	_, err := conn.peer.AddTransceiverFromKind(webrtc.RTPCodecTypeVideo)

	return err
}
