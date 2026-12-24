package net

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

const maxFrameSize = 64 * 1024 * 1024

var errFrameTooLarge = errors.New("frame too large")

type QueryRequest struct {
	Ops     []string `json:"ops"`
	Payload []byte   `json:"payload,omitempty"`
	Lease   string   `json:"lease,omitempty"`
}

type QueryResponse struct {
	Payload []byte `json:"payload,omitempty"`
	Err     string `json:"err,omitempty"`
	Rows    int    `json:"rows,omitempty"`
}

func writeFrame(w io.Writer, v interface{}) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if len(data) > maxFrameSize {
		return fmt.Errorf("%w: size %d exceeds max %d", errFrameTooLarge, len(data), maxFrameSize)
	}
	var hdr [4]byte
	binary.BigEndian.PutUint32(hdr[:], uint32(len(data)))
	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}
	_, err = w.Write(data)
	return err
}

func readFrame(r io.Reader, v interface{}) error {
	var hdr [4]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return err
	}
	length := binary.BigEndian.Uint32(hdr[:])
	if length > maxFrameSize {
		return fmt.Errorf("frame size %d exceeds max %d", length, maxFrameSize)
	}
	buf := make([]byte, length)
	if _, err := io.ReadFull(r, buf); err != nil {
		return err
	}
	return json.Unmarshal(buf, v)
}
