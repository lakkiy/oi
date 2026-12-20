package provider

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"strings"
	"time"
)

// Bound individual events (including the final JSON reply), not the stream.
const maxEventSize = 16 << 20

type output struct {
	strings.Builder
	delta       func(string)
	first, last time.Time
}

func (o *output) appendText(s string) {
	if s == "" {
		return
	}
	o.last = time.Now()
	if o.first.IsZero() {
		o.first = o.last
	}
	o.WriteString(s)
	if o.delta != nil {
		o.delta(s)
	}
}

// Time text delivery at the decoder, before TUI batching. A single
// buffered response or a very short burst cannot give a useful rate.
func (o *output) rate(total, reasoning int) float64 {
	elapsed := o.last.Sub(o.first)
	if elapsed < 100*time.Millisecond || total <= reasoning || reasoning < 0 {
		return 0
	}
	return float64(total-reasoning) / elapsed.Seconds()
}

type streamDecoder interface {
	// completed reports whether the service has sent its last event.
	decode(data []byte, text *output) (completed bool, err error)
	result(text *output) (Response, error)
}

func readResponse(body io.Reader, dec streamDecoder, text *output) (Response, error) {
	// A few gateways answer stream=true with ordinary JSON, or omit Content-Type.
	r := bufio.NewReader(body)
	for {
		b, err := r.Peek(1)
		if err != nil {
			return Response{}, errInterrupted
		}
		if !bytes.ContainsAny(b, " \r\n\t") {
			if b[0] == '{' {
				data, err := io.ReadAll(io.LimitReader(r, maxEventSize+1))
				if err != nil || len(data) > maxEventSize {
					return Response{}, errInvalid
				}
				if _, err := dec.decode(data, text); err != nil {
					return Response{}, err
				}
				return dec.result(text)
			}
			break
		}
		_, _ = r.Discard(1)
	}

	var data []byte
	dispatch := func() (bool, error) {
		event := bytes.TrimSpace(data)
		if len(event) == 0 {
			return false, nil
		}
		if bytes.Equal(event, []byte("[DONE]")) {
			return true, nil
		}
		return dec.decode(event, text)
	}
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 4096), maxEventSize)
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			done, err := dispatch()
			if err != nil {
				return Response{}, err
			}
			if done {
				return dec.result(text)
			}
			data = data[:0]
			continue
		}
		if !bytes.HasPrefix(line, []byte("data:")) {
			continue
		}
		if len(data)+len(line) > maxEventSize {
			return Response{}, errors.New("provider: SSE event too large")
		}
		data = append(data, line[5:]...)
		data = append(data, '\n')
	}
	if scanner.Err() != nil {
		return Response{}, errInterrupted
	}
	if _, err := dispatch(); err != nil {
		return Response{}, err
	}
	return dec.result(text)
}
