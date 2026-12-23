package stats

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type Entry struct {
	Name  string
	Value int64
}

func appendVarint(dst []byte, v uint64) []byte {
	var buf [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(buf[:], v)
	return append(dst, buf[:n]...)
}

func encodeQueryStatsRequest(pattern string, reset bool) []byte {
	var payload []byte
	if pattern != "" {
		// Field 1: pattern (Xray / v2ray)
		payload = append(payload, 0x0a)
		payload = appendVarint(payload, uint64(len(pattern)))
		payload = append(payload, pattern...)
		// Field 3: patterns (sing-box v2ray_api)
		payload = append(payload, 0x1a)
		payload = appendVarint(payload, uint64(len(pattern)))
		payload = append(payload, pattern...)
	}
	if reset {
		payload = append(payload, 0x10, 0x01)
	}
	frame := make([]byte, 5+len(payload))
	frame[0] = 0
	binary.BigEndian.PutUint32(frame[1:5], uint32(len(payload)))
	copy(frame[5:], payload)
	return frame
}

func decodeStatMessage(b []byte) (Entry, error) {
	var entry Entry
	for len(b) > 0 {
		tag, n := binary.Uvarint(b)
		if n <= 0 {
			return entry, errors.New("invalid stat tag")
		}
		b = b[n:]
		fieldNum := tag >> 3
		wireType := tag & 0x7
		switch wireType {
		case 0:
			v, vn := binary.Uvarint(b)
			if vn <= 0 {
				return entry, errors.New("invalid varint")
			}
			b = b[vn:]
			if fieldNum == 2 {
				entry.Value = int64(v)
			}
		case 2:
			l, ln := binary.Uvarint(b)
			if ln <= 0 || uint64(len(b)-ln) < l {
				return entry, errors.New("invalid length-delimited field")
			}
			b = b[ln:]
			chunk := b[:l]
			b = b[l:]
			if fieldNum == 1 {
				entry.Name = string(chunk)
			}
		case 1:
			if len(b) < 8 {
				return entry, errors.New("truncated 64-bit field")
			}
			b = b[8:]
		case 5:
			if len(b) < 4 {
				return entry, errors.New("truncated 32-bit field")
			}
			b = b[4:]
		default:
			return entry, fmt.Errorf("unsupported wire type %d", wireType)
		}
	}
	return entry, nil
}

func decodeQueryStatsResponse(raw []byte) ([]Entry, error) {
	var entries []Entry
	for len(raw) >= 5 {
		compressed := raw[0]
		msgLen := binary.BigEndian.Uint32(raw[1:5])
		raw = raw[5:]
		if uint32(len(raw)) < msgLen {
			return nil, errors.New("truncated gRPC frame")
		}
		msg := raw[:msgLen]
		raw = raw[msgLen:]
		if compressed != 0 {
			return nil, errors.New("compressed gRPC response unsupported")
		}
		for len(msg) > 0 {
			tag, n := binary.Uvarint(msg)
			if n <= 0 {
				return nil, errors.New("invalid response tag")
			}
			msg = msg[n:]
			fieldNum := tag >> 3
			wireType := tag & 0x7
			switch wireType {
			case 2:
				l, ln := binary.Uvarint(msg)
				if ln <= 0 || uint64(len(msg)-ln) < l {
					return nil, errors.New("invalid response length")
				}
				msg = msg[ln:]
				chunk := msg[:l]
				msg = msg[l:]
				if fieldNum == 1 {
					st, err := decodeStatMessage(chunk)
					if err != nil {
						return nil, err
					}
					if st.Name != "" {
						entries = append(entries, st)
					}
				}
			case 0:
				_, vn := binary.Uvarint(msg)
				if vn <= 0 {
					return nil, errors.New("invalid varint in response")
				}
				msg = msg[vn:]
			case 1:
				if len(msg) < 8 {
					return nil, errors.New("truncated 64-bit in response")
				}
				msg = msg[8:]
			case 5:
				if len(msg) < 4 {
					return nil, errors.New("truncated 32-bit in response")
				}
				msg = msg[4:]
			default:
				return nil, fmt.Errorf("unsupported response wire type %d", wireType)
			}
		}
	}
	return entries, nil
}

// QueryUserTraffic fetches and resets per-user traffic counters from either Xray StatsService or sing-box v2ray_api.
func QueryUserTraffic(server string, pattern string, reset bool, timeout time.Duration) (map[string]int64, error) {
	protocols := new(http.Protocols)
	protocols.SetUnencryptedHTTP2(true)
	client := &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			Protocols: protocols,
		},
	}

	reqBody := encodeQueryStatsRequest(pattern, reset)
	endpoint := fmt.Sprintf("http://%s/v2ray.core.app.stats.command.StatsService/QueryStats", strings.TrimPrefix(server, "http://"))
	req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(reqBody))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/grpc")
	req.Header.Set("TE", "trailers")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected HTTP status %d", resp.StatusCode)
	}
	if grpcStatus := resp.Trailer.Get("Grpc-Status"); grpcStatus != "" && grpcStatus != "0" {
		return nil, fmt.Errorf("grpc error status=%s msg=%s", grpcStatus, resp.Trailer.Get("Grpc-Message"))
	}
	if grpcStatus := resp.Header.Get("Grpc-Status"); grpcStatus != "" && grpcStatus != "0" {
		return nil, fmt.Errorf("grpc error status=%s msg=%s", grpcStatus, resp.Header.Get("Grpc-Message"))
	}

	entries, err := decodeQueryStatsResponse(body)
	if err != nil {
		return nil, err
	}
	agg := make(map[string]int64)
	for _, st := range entries {
		if st.Value <= 0 {
			continue
		}
		parts := strings.Split(st.Name, ">>>")
		if len(parts) >= 4 && parts[0] == "user" && parts[1] != "" {
			agg[parts[1]] += st.Value
		}
	}
	return agg, nil
}
