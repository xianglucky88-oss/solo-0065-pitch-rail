package workbench

import (
	"encoding/json"
	"io"
)

func jsonDecoder(body io.Reader) *json.Decoder {
	decoder := json.NewDecoder(body)
	decoder.DisallowUnknownFields()
	return decoder
}
