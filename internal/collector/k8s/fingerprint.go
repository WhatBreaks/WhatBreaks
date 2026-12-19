package k8s

import (
	"regexp"
	"slices"
	"sort"
	"strings"
)

const (
	FingerprintAnnotationPrefix    = "whatbreaks.dev/fingerprint."
	FingerprintFormatVersion       = "wb1"
	FingerprintAlgorithmHMACSHA256 = "hmac-sha256"

	FingerprintInvalidMalformedAnnotation      = "malformed_annotation"
	FingerprintInvalidUnsupportedFormatVersion = "unsupported_format_version"
	FingerprintInvalidScope                    = "invalid_scope"
	FingerprintInvalidGeneration               = "invalid_generation"
	FingerprintInvalidUnsupportedAlgorithm     = "unsupported_algorithm"
	FingerprintInvalidToken                    = "invalid_token"
	FingerprintInvalidUnknownKey               = "unknown_key"
)

// ValueFingerprint carries a customer-supplied fingerprint and its validation result.
type ValueFingerprint struct {
	KeyName       string `json:"key_name"`
	Scope         string `json:"scope"`
	Generation    string `json:"generation"`
	Algorithm     string `json:"algorithm"`
	Token         string `json:"token"`
	Valid         bool   `json:"valid"`
	InvalidReason string `json:"invalid_reason,omitempty"`
}

var (
	fingerprintLabel = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
	fingerprintToken = regexp.MustCompile(`^[0-9a-f]{32,128}$`)
)

// ParseValueFingerprints validates fingerprint annotations against the object's key names.
func ParseValueFingerprints(annotations map[string]string, keyNames []string) []ValueFingerprint {
	var result []ValueFingerprint
	for name, value := range annotations {
		key, prefixed := strings.CutPrefix(name, FingerprintAnnotationPrefix)
		if !prefixed || key == "" {
			continue
		}

		fields := strings.SplitN(value, ":", 6)
		var parts [5]string
		copy(parts[:], fields)
		fingerprint := ValueFingerprint{
			KeyName: key, Scope: parts[1], Generation: parts[2], Algorithm: parts[3], Token: parts[4],
		}
		switch {
		case !slices.Contains(keyNames, key):
			fingerprint.InvalidReason = FingerprintInvalidUnknownKey
		case len(fields) != len(parts):
			fingerprint.InvalidReason = FingerprintInvalidMalformedAnnotation
		case parts[0] != FingerprintFormatVersion:
			fingerprint.InvalidReason = FingerprintInvalidUnsupportedFormatVersion
		case !fingerprintLabel.MatchString(fingerprint.Scope):
			fingerprint.InvalidReason = FingerprintInvalidScope
		case !fingerprintLabel.MatchString(fingerprint.Generation):
			fingerprint.InvalidReason = FingerprintInvalidGeneration
		case fingerprint.Algorithm != FingerprintAlgorithmHMACSHA256:
			fingerprint.InvalidReason = FingerprintInvalidUnsupportedAlgorithm
		case len(fingerprint.Token)%2 != 0 || !fingerprintToken.MatchString(fingerprint.Token):
			fingerprint.InvalidReason = FingerprintInvalidToken
		default:
			fingerprint.Valid = true
		}
		result = append(result, fingerprint)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].KeyName < result[j].KeyName })
	return result
}
