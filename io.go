package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"
	"github.com/pion/webrtc/v4/pkg/media/h264reader"
	"github.com/pion/webrtc/v4/pkg/media/h264writer"
	"github.com/pion/webrtc/v4/pkg/media/ivfreader"
	"github.com/pion/webrtc/v4/pkg/media/ivfwriter"
)

func openIn(name string) (io.ReadCloser, error) {
	if len(name) == 0 || name == "-" {
		return os.Stdin, nil
	}

	return os.Open(name)
}

func openOut(name string) (io.WriteCloser, error) {
	if len(name) == 0 || name == "-" {
		return os.Stdout, nil
	}

	return os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0644)
}

func readRTCP(sender *webrtc.RTPSender) error {
	buf := make([]byte, 1500)

	for {
		if _, _, err := sender.Read(buf); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}

			return err
		}
	}
}

func streamH264(in io.Reader, track *webrtc.TrackLocalStaticSample) error {
	reader, err := h264reader.NewReader(in)

	if err != nil {
		return err
	}

	const frameDuration = 33 * time.Millisecond
	ticker := time.NewTicker(frameDuration)

	for range ticker.C {
		nal, err := reader.NextNAL()

		if errors.Is(err, io.EOF) {
			return nil
		}

		if err != nil {
			return err
		}

		sample := media.Sample{
			Data:     nal.Data,
			Duration: frameDuration,
		}

		if err := track.WriteSample(sample); err != nil {
			return err
		}
	}

	return nil
}

func saveH264(out io.Writer, track *webrtc.TrackRemote) error {
	writer := h264writer.NewWith(out)

	if track.Kind() != webrtc.RTPCodecTypeVideo {
		return fmt.Errorf("unknown track kind: %v", track.Kind())
	}

	for {
		rtp, _, err := track.ReadRTP()

		if errors.Is(err, io.EOF) {
			return nil
		}

		if err != nil {
			return err
		}

		if err := writer.WriteRTP(rtp); err != nil {
			return err
		}
	}
}

func streamIVF(in io.Reader, track *webrtc.TrackLocalStaticSample) error {
	reader, _, err := ivfreader.NewWith(in)

	if err != nil {
		return err
	}

	for {
		frame, _, err := reader.ParseNextFrame()

		if errors.Is(err, io.EOF) {
			return nil
		}

		if err != nil {
			return err
		}

		sample := media.Sample{
			Data:     frame,
			Duration: time.Second / 30,
		}

		if err := track.WriteSample(sample); err != nil {
			return err
		}
	}
}

func saveIVF(out io.Writer, track *webrtc.TrackRemote) error {
	writer, err := ivfwriter.NewWith(out)

	if err != nil {
		return err
	}

	if track.Kind() != webrtc.RTPCodecTypeVideo {
		return fmt.Errorf("unknown track kind: %v", track.Kind())
	}

	for {
		rtp, _, err := track.ReadRTP()

		if errors.Is(err, io.EOF) {
			return nil
		}

		if err != nil {
			return err
		}

		if err := writer.WriteRTP(rtp); err != nil {
			return err
		}
	}
}
