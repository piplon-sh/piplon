package probe

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"io"
	"testing"
)

// The tests build frames by the layout AWS documents for
// application/vnd.amazon.eventstream: a 12-byte prelude (total length,
// headers length, CRC32 of those 8 bytes), the headers, the payload, and a
// CRC32 of everything before it. Recorded Bedrock answers check the decoder
// against real bytes.

// frame encodes one message from raw header bytes and a payload.
func frame(headers, payload []byte) []byte {
	total := 12 + len(headers) + len(payload) + 4
	var b bytes.Buffer
	_ = binary.Write(&b, binary.BigEndian, uint32(total))        //nolint:gosec // test frames are a few bytes
	_ = binary.Write(&b, binary.BigEndian, uint32(len(headers))) //nolint:gosec // idem
	_ = binary.Write(&b, binary.BigEndian, crc32.ChecksumIEEE(b.Bytes()))
	b.Write(headers)
	b.Write(payload)
	_ = binary.Write(&b, binary.BigEndian, crc32.ChecksumIEEE(b.Bytes()))
	return b.Bytes()
}

// header encodes one header of value type typ with its raw value bytes,
// length prefix included for the variable-length types.
func header(name string, typ byte, value []byte) []byte {
	b := append([]byte{byte(len(name))}, name...) //nolint:gosec // test header names are short
	return append(append(b, typ), value...)
}

// str encodes a string header (type 7).
func str(name, value string) []byte {
	v := binary.BigEndian.AppendUint16(nil, uint16(len(value))) //nolint:gosec // test values are short
	return header(name, 7, append(v, value...))
}

func headers(hs ...[]byte) []byte { return bytes.Join(hs, nil) }

func decodeAll(t *testing.T, data []byte) ([]esMessage, error) {
	t.Helper()
	var got []esMessage
	err := readEventStream(bytes.NewReader(data), func(m esMessage) bool {
		got = append(got, m)
		return true
	})
	return got, err
}

func TestEventStreamDecodesMessagesInOrder(t *testing.T) {
	data := append(
		frame(headers(str(":message-type", "event"), str(":event-type", "messageStart")), []byte(`{"role":"assistant"}`)),
		frame(headers(str(":message-type", "event"), str(":event-type", "contentBlockDelta")), []byte(`{"delta":{"text":"READY"}}`))...)
	got, err := decodeAll(t, data)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d messages, want 2", len(got))
	}
	if got[0].Headers[":event-type"] != "messageStart" || string(got[0].Payload) != `{"role":"assistant"}` {
		t.Errorf("message 1: %+v", got[0])
	}
	if got[1].Headers[":event-type"] != "contentBlockDelta" || got[1].Headers[":message-type"] != "event" {
		t.Errorf("message 2: %+v", got[1])
	}
}

func TestEventStreamSkipsHeadersOfEveryOtherType(t *testing.T) {
	hs := headers(
		header("t", 0, nil), header("f", 1, nil),
		header("byte", 2, []byte{9}),
		header("short", 3, []byte{0, 1}),
		header("int", 4, []byte{0, 0, 0, 1}),
		header("long", 5, make([]byte, 8)),
		header("bytes", 6, []byte{0, 3, 'a', 'b', 'c'}),
		header("time", 8, make([]byte, 8)),
		header("uuid", 9, make([]byte, 16)),
		str(":event-type", "metadata"),
	)
	got, err := decodeAll(t, frame(hs, []byte(`{}`)))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Headers[":event-type"] != "metadata" || len(got[0].Headers) != 1 {
		t.Errorf("got %+v, want only the string header, read after all the others", got)
	}
}

func TestEventStreamEmptyStreamIsNotAnError(t *testing.T) {
	if got, err := decodeAll(t, nil); err != nil || len(got) != 0 {
		t.Errorf("got %v, %v", got, err)
	}
}

func TestEventStreamStopsWhenAsked(t *testing.T) {
	f := frame(headers(str(":event-type", "a")), nil)
	n := 0
	err := readEventStream(bytes.NewReader(bytes.Repeat(f, 3)), func(esMessage) bool { n++; return false })
	if err != nil || n != 1 {
		t.Errorf("read %d messages, err %v; want 1 and nil", n, err)
	}
}

func TestEventStreamRejectsBrokenFrames(t *testing.T) {
	ok := frame(headers(str(":event-type", "contentBlockDelta")), []byte(`{"delta":{"text":"REA"}}`))
	corrupt := func(i int) []byte {
		b := bytes.Clone(ok)
		b[i] ^= 0xff
		return b
	}
	// prelude is a bare prelude declaring total and headers lengths, with a
	// valid checksum.
	prelude := func(total, hlen uint32) []byte {
		b := binary.BigEndian.AppendUint32(nil, total)
		b = binary.BigEndian.AppendUint32(b, hlen)
		return binary.BigEndian.AppendUint32(b, crc32.ChecksumIEEE(b))
	}
	// Headers length past the payload, every checksum valid.
	pastPayload := frame(nil, []byte("xyz"))
	copy(pastPayload, prelude(uint32(len(pastPayload)), 100)) //nolint:gosec // a few bytes
	binary.BigEndian.PutUint32(pastPayload[len(pastPayload)-4:], crc32.ChecksumIEEE(pastPayload[:len(pastPayload)-4]))

	tests := []struct {
		name string
		data []byte
		want error
	}{
		{"cut inside the prelude", ok[:7], io.ErrUnexpectedEOF},
		{"cut inside the payload", ok[:len(ok)-6], io.ErrUnexpectedEOF},
		{"good frame then a cut one", append(bytes.Clone(ok), ok[:20]...), io.ErrUnexpectedEOF},
		{"prelude checksum", corrupt(9), errEventStream},
		{"message checksum", corrupt(len(ok) - 6), errEventStream},
		{"length beyond the limit", prelude(maxEventStreamMessage+1, 0), errEventStream},
		{"length below the minimum", prelude(8, 0), errEventStream},
		{"headers longer than the message", pastPayload, errEventStream},
		{"header value past its section", frame(header("s", 7, []byte{0, 50, 'a'}), nil), errEventStream},
		{"unknown header type", frame(header("s", 42, nil), nil), errEventStream},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := decodeAll(t, tt.data); !errors.Is(err, tt.want) {
				t.Errorf("got %v, want %v", err, tt.want)
			}
		})
	}
}
