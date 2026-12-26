package runners

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"time"
)

const (
	HeaderRunID     = "X-Pentest-Run-ID"
	HeaderSignature = "X-Pentest-Signature"
	HeaderStepID    = "X-Pentest-Step-ID"
	HeaderTimestamp = "X-Pentest-Timestamp"
)

func BodySHA256(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

func CanonicalString(runID, stepID, timestamp, method, path string, body []byte) string {
	return runID + "\n" + stepID + "\n" + timestamp + "\n" + method + "\n" + path + "\n" + BodySHA256(body)
}

func Sign(secret []byte, runID, stepID, timestamp, method, path string, body []byte) string {
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(CanonicalString(runID, stepID, timestamp, method, path, body)))
	return hex.EncodeToString(mac.Sum(nil))
}

func BuildHeaders(secret []byte, runID, stepID string, ts time.Time, method, path string, body []byte) http.Header {
	timestamp := ts.UTC().Format(time.RFC3339Nano)
	headers := make(http.Header)
	headers.Set(HeaderRunID, runID)
	headers.Set(HeaderStepID, stepID)
	headers.Set(HeaderTimestamp, timestamp)
	headers.Set(HeaderSignature, Sign(secret, runID, stepID, timestamp, method, path, body))
	return headers
}

func VerifyHeaders(secret []byte, headers http.Header, runID, stepID, method, path string, body []byte) bool {
	signature := headers.Get(HeaderSignature)
	if signature == "" {
		return false
	}
	if headers.Get(HeaderRunID) != runID || headers.Get(HeaderStepID) != stepID {
		return false
	}
	timestamp := headers.Get(HeaderTimestamp)
	if timestamp == "" {
		return false
	}
	expected := Sign(secret, runID, stepID, timestamp, method, path, body)
	return hmac.Equal([]byte(expected), []byte(signature))
}

func DeriveRequest(action, target string) (string, string, []byte, bool) {
	switch action {
	case "http_baseline":
		return http.MethodGet, "/", nil, true
	case "dns_baseline":
		return "DNS", target, nil, true
	case "tls_baseline":
		return "TLS", target, nil, true
	default:
		return "", "", nil, false
	}
}
