package toolgateway

import (
	"io"
)

func readToolResponseBody(reader io.Reader, maxBytes int64) ([]byte, bool, error) {
	if maxBytes <= 0 || maxBytes == int64(^uint64(0)>>1) {
		body, err := io.ReadAll(reader)
		return body, false, err
	}
	body, err := io.ReadAll(io.LimitReader(reader, maxBytes+1))
	if err != nil {
		return nil, false, err
	}
	truncated := int64(len(body)) > maxBytes
	if truncated {
		body = body[:int(maxBytes)]
	}
	return body, truncated, nil
}
