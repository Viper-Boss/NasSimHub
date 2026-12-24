// SPDX-License-Identifier: AGPL-3.0-only

// Package btlite is a deliberately small BitTorrent client for moving release
// packages between installations. It speaks the standard protocol (BEP 3, 5, 9,
// 10, 43 and 44) over IPv4 and TCP, for single-file torrents with a known size.
//
// Nothing received here is trusted. Piece hashes only prove that the bytes match
// an info hash; callers must verify the release signature before using a file.
package btlite

import (
	"errors"
	"math"
	"sort"
	"strconv"
)

var errBencode = errors.New("invalid bencoding")

const maxDepth = 12

// Raw keeps an already encoded value unchanged when it is encoded again.
type Raw []byte

type dict = map[string]any

// Encode supports int64, string, []byte, Raw, []any and map[string]any.
func Encode(value any) []byte { return appendValue(nil, value) }

func appendValue(out []byte, value any) []byte {
	switch v := value.(type) {
	case int:
		return appendValue(out, int64(v))
	case int64:
		out = append(out, 'i')
		out = strconv.AppendInt(out, v, 10)
		return append(out, 'e')
	case string:
		out = strconv.AppendInt(out, int64(len(v)), 10)
		out = append(out, ':')
		return append(out, v...)
	case []byte:
		return appendValue(out, string(v))
	case Raw:
		return append(out, v...)
	case []any:
		out = append(out, 'l')
		for _, item := range v {
			out = appendValue(out, item)
		}
		return append(out, 'e')
	case dict:
		keys := make([]string, 0, len(v))
		for key := range v {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		out = append(out, 'd')
		for _, key := range keys {
			out = appendValue(out, key)
			out = appendValue(out, v[key])
		}
		return append(out, 'e')
	}
	panic("btlite: unsupported bencode type")
}

// Decode reads exactly one value. Strings become string, integers int64.
func Decode(data []byte) (any, error) {
	value, rest, err := decodeNext(data)
	if err == nil && len(rest) != 0 {
		err = errBencode
	}
	return value, err
}

// decodeNext returns the unread tail, as needed for ut_metadata messages.
func decodeNext(data []byte) (any, []byte, error) {
	d := decoder{data: data}
	value, err := d.value(0)
	if err != nil {
		return nil, nil, err
	}
	return value, data[d.at:], nil
}

type decoder struct {
	data []byte
	at   int
}

func (d *decoder) value(depth int) (any, error) {
	if d.at >= len(d.data) || depth > maxDepth {
		return nil, errBencode
	}
	switch c := d.data[d.at]; {
	case c == 'i':
		d.at++
		return d.number('e')
	case c >= '0' && c <= '9':
		return d.text()
	case c == 'l':
		d.at++
		list := []any{}
		for {
			if d.at >= len(d.data) {
				return nil, errBencode
			}
			if d.data[d.at] == 'e' {
				d.at++
				return list, nil
			}
			item, err := d.value(depth + 1)
			if err != nil {
				return nil, err
			}
			list = append(list, item)
		}
	case c == 'd':
		d.at++
		out := dict{}
		for {
			if d.at >= len(d.data) {
				return nil, errBencode
			}
			if d.data[d.at] == 'e' {
				d.at++
				return out, nil
			}
			key, err := d.text()
			if err != nil {
				return nil, err
			}
			if _, duplicate := out[key]; duplicate {
				return nil, errBencode
			}
			item, err := d.value(depth + 1)
			if err != nil {
				return nil, err
			}
			out[key] = item
		}
	}
	return nil, errBencode
}

func (d *decoder) number(end byte) (int64, error) {
	start := d.at
	for d.at < len(d.data) && d.data[d.at] != end {
		if d.at-start > 20 {
			return 0, errBencode
		}
		d.at++
	}
	if d.at >= len(d.data) {
		return 0, errBencode
	}
	text := string(d.data[start:d.at])
	d.at++
	n, err := strconv.ParseInt(text, 10, 64)
	if err != nil || strconv.FormatInt(n, 10) != text {
		return 0, errBencode
	}
	return n, nil
}

func (d *decoder) text() (string, error) {
	n, err := d.number(':')
	if err != nil || n < 0 || n > math.MaxInt32 || n > int64(len(d.data)-d.at) {
		return "", errBencode
	}
	start := d.at
	d.at += int(n)
	return string(d.data[start:d.at]), nil
}

func field[T any](value any, key string) (T, bool) {
	var zero T
	d, ok := value.(dict)
	if !ok {
		return zero, false
	}
	v, ok := d[key].(T)
	return v, ok
}
