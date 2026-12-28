package web

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	maxRequest  = 1 << 20
	maxResponse = 4 << 20
)

type apiError struct {
	Status  int    `json:"-"`
	Code    string `json:"code"`
	Message string `json:"message"`
	Line    int    `json:"line,omitempty"`
	Column  int    `json:"column,omitempty"`
}

func (e *apiError) Error() string { return e.Message }

type reply struct {
	Data        any          `json:"data,omitempty"`
	Error       *apiError    `json:"error,omitempty"`
	Transaction *transaction `json:"transaction,omitempty"`
}

func reject(w http.ResponseWriter, status int, code, message string) {
	respond(w, reply{Error: &apiError{Status: status, Code: code, Message: message}})
}

func respond(w http.ResponseWriter, r reply) {
	if r.Error != nil {
		r.Data = nil
	}
	body, err := json.Marshal(r)
	if err != nil || len(body) > maxResponse {
		r.Error = &apiError{Status: 422, Code: "too_large", Message: "応答が 4 MiB を超えます。取得範囲を絞ってください。"}
		r.Data = nil
		body, _ = json.Marshal(r)
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if r.Error != nil {
		w.WriteHeader(r.Error.Status)
	}
	w.Write(body)
}

var invalidJSON = &apiError{Status: 400, Code: "invalid", Message: "JSON の形式または指定項目が不正です。"}

func readObject(w http.ResponseWriter, r *http.Request) (map[string]json.RawMessage, *apiError) {
	media, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" || len(r.Header.Values("Content-Type")) != 1 ||
		(params["charset"] != "" && !strings.EqualFold(params["charset"], "utf-8")) || r.Header.Get("Content-Encoding") != "" {
		return nil, &apiError{Status: 415, Code: "media", Message: "UTF-8 の application/json が必要です。"}
	}
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRequest))
	if _, large := errors.AsType[*http.MaxBytesError](err); large {
		return nil, &apiError{Status: 413, Code: "too_large", Message: "要求は 1 MiB までです。"}
	}
	if err != nil || !utf8.Valid(b) || !json.Valid(b) || !validSurrogates(b) {
		return nil, invalidJSON
	}
	d := json.NewDecoder(bytes.NewReader(b))
	if tok, _ := d.Token(); tok != json.Delim('{') {
		return nil, invalidJSON
	}
	fields := map[string]json.RawMessage{}
	for d.More() {
		key, _ := d.Token()
		name := key.(string)
		var value json.RawMessage
		if len(fields) >= 8 || fields[name] != nil || d.Decode(&value) != nil || string(value) == "null" {
			return nil, invalidJSON
		}
		fields[name] = value
	}
	return fields, nil
}

// encoding/json silently replaces unpaired UTF-16 escapes with U+FFFD.
// After json.Valid, every backslash begins a complete escape. Reject lossy
// conversions before a key or SQL literal can alias a different value.
func validSurrogates(b []byte) bool {
	for i := 0; i < len(b); i++ {
		if b[i] != '\\' {
			continue
		}
		i++
		if b[i] != 'u' {
			continue
		}
		n, _ := strconv.ParseUint(string(b[i+1:i+5]), 16, 16)
		i += 4
		if n < 0xd800 || n > 0xdfff {
			continue
		}
		if n >= 0xdc00 || i+6 >= len(b) || string(b[i+1:i+3]) != "\\u" {
			return false
		}
		low, _ := strconv.ParseUint(string(b[i+3:i+7]), 16, 16)
		if low < 0xdc00 || low > 0xdfff {
			return false
		}
		i += 6
	}
	return true
}

// API inputs are flat structs. Require exact field names, including case,
// so that two spellings cannot overwrite the same field (e.g. confirm).
func decode(fields map[string]json.RawMessage, target any) error {
	v := reflect.ValueOf(target).Elem()
	matched := 0
	for i := 0; i < v.NumField(); i++ {
		name, _, _ := strings.Cut(v.Type().Field(i).Tag.Get("json"), ",")
		if raw, ok := fields[name]; ok {
			if json.Unmarshal(raw, v.Field(i).Addr().Interface()) != nil {
				return invalidJSON
			}
			matched++
		}
	}
	if matched != len(fields) {
		return invalidJSON
	}
	return nil
}
