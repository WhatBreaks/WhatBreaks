package k8s

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

const fixtureFingerprintToken = "0123456789abcdef0123456789abcdef"

func TestParseValueFingerprints(t *testing.T) {
	const annotation = FingerprintAnnotationPrefix + "password"
	const header = "wb1:scope_1:generation-1:hmac-sha256:"
	keys := []string{"password"}

	if got := ParseValueFingerprints(nil, keys); got != nil {
		t.Fatal("no annotations must return nil")
	}
	if got := ParseValueFingerprints(map[string]string{"unrelated": "value", FingerprintAnnotationPrefix: header + fixtureFingerprintToken}, keys); got != nil {
		t.Fatal("unrelated annotations and empty key suffixes must be ignored")
	}
	want := ValueFingerprint{
		KeyName: "password", Scope: "scope_1", Generation: "generation-1",
		Algorithm: FingerprintAlgorithmHMACSHA256, Token: fixtureFingerprintToken, Valid: true,
	}
	if got := ParseValueFingerprints(map[string]string{annotation: header + fixtureFingerprintToken}, keys); !reflect.DeepEqual(got, []ValueFingerprint{want}) {
		t.Fatal("valid annotation did not preserve the expected fields")
	}

	for _, tc := range []struct {
		name, value, reason string
	}{
		{"missing fields", "wb1:scope", FingerprintInvalidMalformedAnnotation},
		{"too many fields", header + fixtureFingerprintToken + ":extra", FingerprintInvalidMalformedAnnotation},
		{"empty value", "", FingerprintInvalidMalformedAnnotation},
		{"unknown version", "wb2:scope:generation:hmac-sha256:" + fixtureFingerprintToken, FingerprintInvalidUnsupportedFormatVersion},
		{"empty scope", "wb1::generation:hmac-sha256:" + fixtureFingerprintToken, FingerprintInvalidScope},
		{"scope with whitespace", "wb1:two words:generation:hmac-sha256:" + fixtureFingerprintToken, FingerprintInvalidScope},
		{"scope too long", "wb1:" + strings.Repeat("s", 65) + ":generation:hmac-sha256:" + fixtureFingerprintToken, FingerprintInvalidScope},
		{"empty generation", "wb1:scope::hmac-sha256:" + fixtureFingerprintToken, FingerprintInvalidGeneration},
		{"unkeyed algorithm", "wb1:scope:generation:sha256:" + fixtureFingerprintToken, FingerprintInvalidUnsupportedAlgorithm},
		{"uppercase algorithm", "wb1:scope:generation:HMAC-SHA256:" + fixtureFingerprintToken, FingerprintInvalidUnsupportedAlgorithm},
		{"uppercase token", header + strings.ToUpper(fixtureFingerprintToken), FingerprintInvalidToken},
		{"odd-length token", header + fixtureFingerprintToken + "0", FingerprintInvalidToken},
		{"short token", header + fixtureFingerprintToken[:30], FingerprintInvalidToken},
		{"non-hex token", header + fixtureFingerprintToken[:31] + "g", FingerprintInvalidToken},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := ParseValueFingerprints(map[string]string{annotation: tc.value}, keys)
			if len(got) != 1 || got[0].Valid || got[0].InvalidReason != tc.reason {
				t.Errorf("expected one invalid record with reason %q", tc.reason)
			}
		})
	}

	got := ParseValueFingerprints(map[string]string{
		FingerprintAnnotationPrefix + "z": header + fixtureFingerprintToken,
		FingerprintAnnotationPrefix + "a": header + fixtureFingerprintToken,
		annotation:                        header + fixtureFingerprintToken,
	}, keys)
	if len(got) != 3 || got[0].KeyName != "a" || got[1].KeyName != "password" || got[2].KeyName != "z" {
		t.Fatal("expected records sorted by key name")
	}
	if got[0].Valid || got[0].InvalidReason != FingerprintInvalidUnknownKey || got[0].Token != fixtureFingerprintToken {
		t.Fatal("unknown key must be invalid and preserve the parsed fields")
	}
}

func TestNormalizeValueFingerprints(t *testing.T) {
	normalizer := NewNormalizer("cluster", "workspace", "fixture")
	for _, tc := range []struct {
		name, original string
		normalize      func(ObjectMeta) []byte
	}{
		{
			"Secret", `{"cluster_id":"cluster","key_names":["password"],"name":"fixture","namespace":"default","type":"Opaque"}`,
			func(meta ObjectMeta) []byte {
				return normalizer.NormalizeSecret(&SecretMetadata{ObjectMeta: meta, Type: "Opaque", KeyNames: []string{"password"}})[0].Data
			},
		},
		{
			"ConfigMap", `{"cluster_id":"cluster","keys":["password"],"name":"fixture","namespace":"default"}`,
			func(meta ObjectMeta) []byte {
				return normalizer.NormalizeConfigMap(&ConfigMap{ObjectMeta: meta, Data: map[string]string{"password": "synthetic value outside the evidence"}})[0].Data
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			meta := ObjectMeta{Name: "fixture", Namespace: "default"}
			if got := string(tc.normalize(meta)); got != tc.original {
				t.Fatal("evidence without annotations changed")
			}
			meta.Annotations = map[string]string{"unrelated": "value"}
			if got := string(tc.normalize(meta)); got != tc.original {
				t.Fatal("unrelated annotation changed evidence")
			}
			meta.Annotations[FingerprintAnnotationPrefix+"password"] = "wb1:scope:generation:hmac-sha256:" + fixtureFingerprintToken
			var data map[string]json.RawMessage
			if err := json.Unmarshal(tc.normalize(meta), &data); err != nil {
				t.Fatal(err)
			}
			want := `[{"key_name":"password","scope":"scope","generation":"generation","algorithm":"hmac-sha256","token":"` + fixtureFingerprintToken + `","valid":true}]`
			if string(data["fingerprints"]) != want {
				t.Fatal("normalized evidence did not contain the expected fingerprint")
			}
			delete(data, "fingerprints")
			original, err := json.Marshal(data)
			if err != nil || string(original) != tc.original {
				t.Fatal("adding a fingerprint changed other evidence fields")
			}
		})
	}
}
