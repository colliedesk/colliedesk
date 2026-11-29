package lifecycle_test

import "mime"

type mimeDecoder struct{}

func (mimeDecoder) decode(value string) (string, error) {
	return new(mime.WordDecoder).DecodeHeader(value)
}
