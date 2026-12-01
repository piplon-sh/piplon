package probe

import (
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
)

// errEventStream wraps a frame that breaks the event-stream format: a bad
// checksum or a length that does not add up.
var errEventStream = errors.New("malformed event stream")

// AWS event-stream framing (application/vnd.amazon.eventstream): a prelude
// of total length, headers length and the CRC32 of those 8 bytes, then the
// headers, the payload, and the CRC32 of everything before it.
const (
	preludeLen  = 12
	checksumLen = 4
	// maxEventStreamMessage bounds one message; probe replies are tiny and
	// AWS caps a message at 16 MiB.
	maxEventStreamMessage = 1 << 20
)

// esMessage is one decoded event-stream message. Only string headers are
// kept: they are the only ones Bedrock uses (:message-type, :event-type,
// :exception-type, :error-code, :error-message).
type esMessage struct {
	Headers map[string]string
	Payload []byte
}

// readEventStream calls fn for every message in r, in order, until fn
// returns false or r ends. It returns nil at the end of r on a message
// boundary, io.ErrUnexpectedEOF when r ends inside a message, and an error
// wrapping errEventStream for a frame that fails its checks.
func readEventStream(r io.Reader, fn func(esMessage) bool) error {
	for {
		m, err := readMessage(r)
		switch {
		case errors.Is(err, io.EOF):
			return nil
		case err != nil:
			return err
		case !fn(m):
			return nil
		}
	}
}

// readMessage reads one message. It returns io.EOF only when r ends before
// the first byte of the message.
func readMessage(r io.Reader) (esMessage, error) {
	var prelude [preludeLen]byte
	if _, err := io.ReadFull(r, prelude[:]); err != nil {
		return esMessage{}, err // io.EOF before any byte, else io.ErrUnexpectedEOF
	}
	total := binary.BigEndian.Uint32(prelude[0:])
	hlen := binary.BigEndian.Uint32(prelude[4:])
	if crc32.ChecksumIEEE(prelude[:8]) != binary.BigEndian.Uint32(prelude[8:]) {
		return esMessage{}, fmt.Errorf("%w: prelude checksum", errEventStream)
	}
	if total < preludeLen+checksumLen || total > maxEventStreamMessage {
		return esMessage{}, fmt.Errorf("%w: message length %d", errEventStream, total)
	}
	if hlen > total-preludeLen-checksumLen {
		return esMessage{}, fmt.Errorf("%w: headers length %d in a %d-byte message", errEventStream, hlen, total)
	}
	rest := make([]byte, total-preludeLen)
	if _, err := io.ReadFull(r, rest); err != nil {
		if errors.Is(err, io.EOF) {
			err = io.ErrUnexpectedEOF
		}
		return esMessage{}, err
	}
	body, sum := rest[:len(rest)-checksumLen], rest[len(rest)-checksumLen:]
	crc := crc32.Update(crc32.ChecksumIEEE(prelude[:]), crc32.IEEETable, body)
	if crc != binary.BigEndian.Uint32(sum) {
		return esMessage{}, fmt.Errorf("%w: message checksum", errEventStream)
	}
	headers, err := parseHeaders(body[:hlen])
	if err != nil {
		return esMessage{}, err
	}
	return esMessage{Headers: headers, Payload: body[hlen:]}, nil
}

// headerSizes is the value size of each fixed-size header type; types 6
// (bytes) and 7 (string) carry a 2-byte length instead.
var headerSizes = map[byte]int{0: 0, 1: 0, 2: 1, 3: 2, 4: 4, 5: 8, 8: 8, 9: 16}

const (
	headerBytes  = 6
	headerString = 7
)

// parseHeaders reads every header of b and keeps the string ones.
func parseHeaders(b []byte) (map[string]string, error) {
	out := map[string]string{}
	for len(b) > 0 {
		n := int(b[0])
		if len(b) < 1+n+1 {
			return nil, fmt.Errorf("%w: header name", errEventStream)
		}
		name, typ := string(b[1:1+n]), b[1+n]
		b = b[2+n:]
		size, fixed := headerSizes[typ]
		if !fixed {
			if (typ != headerBytes && typ != headerString) || len(b) < 2 {
				return nil, fmt.Errorf("%w: header %s of type %d", errEventStream, name, typ)
			}
			size, b = int(binary.BigEndian.Uint16(b)), b[2:]
		}
		if len(b) < size {
			return nil, fmt.Errorf("%w: header %s value", errEventStream, name)
		}
		if typ == headerString {
			out[name] = string(b[:size])
		}
		b = b[size:]
	}
	return out, nil
}
