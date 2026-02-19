package main

import (
	"context"
	"log"
	"sync"

	"github.com/pion/webrtc/v4"
)

type connection struct {
	id, idS, local, remote string
	peer                   *webrtc.PeerConnection
	pendingCandidates      []*webrtc.ICECandidate
	pendingCandidatesMu    *sync.Mutex
	onConnected            context.Context
	onConnectedCancel      context.CancelFunc
	onDisconnected         context.Context
	onDisconnectedCancel   context.CancelFunc
}

func openConnection(cfg webrtc.Configuration, id, local, remote string) (connection, error) {
	peer, err := webrtc.NewPeerConnection(cfg)

	if err != nil {
		return connection{}, err
	}

	onConnected, onConnectedCancel := context.WithCancel(context.Background())
	onDisconnected, onDisconnectedCancel := context.WithCancel(context.Background())

	idShort := id

	if len(id) >= 4 {
		idShort = id[len(id)-4:]
	}

	conn := connection{
		id:                   id,
		idS:                  idShort,
		local:                local,
		remote:               remote,
		peer:                 peer,
		pendingCandidates:    make([]*webrtc.ICECandidate, 0),
		pendingCandidatesMu:  &sync.Mutex{},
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
	log.Printf("%v: %v <-> %v", conn.idS, conn.local, conn.remote)

	return conn, nil
}

func (conn connection) Close() error {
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

func (conn connection) handleICE(ice signalingICE) error {
	log.Printf("%v: got remote ICE: %v", conn.idS, ice.Data.Candidate)

	return conn.peer.AddICECandidate(ice.Data)
}

func (conn connection) onICECandidate(cand *webrtc.ICECandidate) {
	if cand == nil {
		return
	}

	log.Printf("%v: got local ICE: %v", conn.idS, cand.ToJSON().Candidate)

	conn.pendingCandidatesMu.Lock()
	defer conn.pendingCandidatesMu.Unlock()

	if conn.peer.RemoteDescription() == nil {
		conn.pendingCandidates = append(conn.pendingCandidates, cand)
	} else {
		data := signalingICE{
			ConnID:  conn.id,
			ReplyTo: conn.local,
			Data:    cand.ToJSON(),
		}

		if err := sendICE(conn.remote, data); err != nil {
			log.Print(err)
		}
	}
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

func (conn connection) handleSDP(sdp signalingSDP) error {
	log.Printf("%v: got remote SDP", conn.idS)

	if err := conn.peer.SetRemoteDescription(sdp.Data); err != nil {
		return err
	}

	if conn.peer.LocalDescription() != nil {
		return nil
	}

	answer, err := conn.peer.CreateAnswer(nil)

	if err != nil {
		return err
	}

	data := signalingSDP{
		ConnID:  conn.id,
		ReplyTo: conn.local,
		Data:    answer,
	}

	if err := sendSDP(conn.remote, data); err != nil {
		return err
	}

	if err := conn.peer.SetLocalDescription(answer); err != nil {
		return err
	}

	log.Printf("%v: answer sent", conn.idS)

	conn.pendingCandidatesMu.Lock()
	defer conn.pendingCandidatesMu.Unlock()

	for _, cand := range conn.pendingCandidates {
		data := signalingICE{
			ConnID:  conn.id,
			ReplyTo: conn.local,
			Data:    cand.ToJSON(),
		}

		if err := sendICE(conn.remote, data); err != nil {
			return err
		}
	}

	conn.pendingCandidates = make([]*webrtc.ICECandidate, 0)

	return nil
}

func (conn connection) sendOffer() error {
	offer, err := conn.peer.CreateOffer(nil)

	if err != nil {
		return err
	}

	if err := conn.peer.SetLocalDescription(offer); err != nil {
		return err
	}

	data := signalingSDP{
		ConnID:  conn.id,
		ReplyTo: conn.local,
		Data:    offer,
	}

	if err := sendSDP(conn.remote, data); err != nil {
		return err
	}

	log.Printf("%v: offer sent", conn.idS)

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
