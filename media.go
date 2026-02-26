package main

import (
	"errors"
	"io"
	"time"

	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"
	"github.com/pion/webrtc/v4/pkg/media/ivfreader"
	"github.com/pion/webrtc/v4/pkg/media/ivfwriter"
)

func isStdinClosed(err error) bool {
	if err == nil {
		return false
	}

	return err.Error() == "read /dev/stdin: file already closed"
}

func isPipeClosed(err error) bool {
	if err == nil {
		return false
	}

	return err.Error() == "io: read/write on closed pipe"
}

func readRTCP(sender *webrtc.RTPSender) error {
	buf := make([]byte, 1500)

	for {
		if _, _, err := sender.Read(buf); err != nil {
			if errors.Is(err, io.EOF) || isPipeClosed(err) {
				return nil
			}

			return err
		}
	}
}

func readIVF(in io.Reader, out chan<- media.Sample) error {
	reader, header, err := ivfreader.NewWith(in)

	if err != nil {
		return err
	}

	fps := float32(header.TimebaseDenominator) / float32(header.TimebaseNumerator)
	frameDuration := time.Second / time.Duration(fps)
	ticker := time.NewTicker(frameDuration)

	for range ticker.C {
		frame, _, err := reader.ParseNextFrame()

		if errors.Is(err, io.EOF) || isStdinClosed(err) {
			return nil
		}

		if err != nil {
			return err
		}

		sample := media.Sample{
			Data:     frame,
			Duration: frameDuration,
		}

		select {
		case out <- sample:
		default:
			return errors.New("buffer exhaustion")
		}
	}

	return nil
}

func writeIVF(track *webrtc.TrackLocalStaticSample, sample media.Sample) error {
	return track.WriteSample(sample)
}

func saveIVF(out io.Writer, track *webrtc.TrackRemote) error {
	writer, err := ivfwriter.NewWith(out)

	if err != nil {
		return err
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
