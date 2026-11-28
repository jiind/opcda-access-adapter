package opcua

import (
	"strings"
	"testing"
	"time"
)

func TestEndpointServiceRejectsUnusableAdvertisedURLs(t *testing.T) {
	const pathPrefix = "opc.tcp://127.0.0.1:4840/"
	for _, test := range []struct {
		name string
		url  string
	}{
		{"required", ""},
		{"missing host", "opc.tcp:///source"},
		{"opaque URL", "opc.tcp:host:4840"},
		{"wrong scheme", "https://127.0.0.1:4840/"},
		{"credentials", "opc.tcp://user:fixture-secret@localhost:4840"},
		{"malformed URL with credentials", "opc.tcp://user:fixture-secret@localhost:port"},
		{"port zero", "opc.tcp://127.0.0.1:000"},
		{"port too high", "opc.tcp://127.0.0.1:65536"},
		{"empty port", "opc.tcp://localhost:"},
		{"IPv4 wildcard", "opc.tcp://0.0.0.0:4840"},
		{"IPv6 wildcard", "opc.tcp://[::]:4840"},
		{"mapped IPv4 wildcard", "opc.tcp://[::ffff:0.0.0.0]:4840"},
		{"wildcard name", "opc.tcp://*:4840"},
		{"unbracketed IPv6", "opc.tcp://::1:4840"},
		{"bracketed host name", "opc.tcp://[localhost]:4840"},
		{"space in path", pathPrefix + "line 1"},
		{"invalid query escape", pathPrefix + "line?view=%2"},
		{"invalid UTF-8", pathPrefix + "\xff"},
		{"at the byte limit", pathPrefix + strings.Repeat("x", MaxEndpointURLBytes-len(pathPrefix))},
	} {
		t.Run(test.name, func(t *testing.T) {
			configuration := testEndpointConfig()
			configuration.EndpointURL = test.url
			if _, err := NewEndpointService(configuration); err == nil || !strings.Contains(err.Error(), "OPC UA endpoint URL") || strings.Contains(err.Error(), "fixture-secret") {
				t.Fatalf("unexpected endpoint validation error %v", err)
			}
		})
	}
}

func TestEndpointServicePublishesTheConfiguredURL(t *testing.T) {
	const pathPrefix = "opc.tcp://localhost:4840/"
	for _, configured := range []string{
		"opc.tcp://localhost",
		"opc.tcp://host.example:1/line%20one",
		"opc.tcp://127.0.0.1:65535/source/",
		"opc.tcp://[::1]:4840/source",
		"opc.tcp://[fe80::1%25Ethernet]:4840/source",
		pathPrefix + strings.Repeat("x", MaxEndpointURLBytes-len(pathPrefix)-1),
	} {
		configuration := testEndpointConfig()
		configuration.EndpointURL = configured
		service, err := NewEndpointService(configuration)
		if err != nil {
			t.Fatalf("valid endpoint of %d bytes was rejected: %v", len(configured), err)
		}
		result := service.GetEndpoints(GetEndpointsRequest{}, time.Now())
		if len(result.Endpoints) != 1 {
			t.Fatalf("got %d endpoints, want 1", len(result.Endpoints))
		}
		endpoint := result.Endpoints[0]
		if endpoint.EndpointURL != configured || len(endpoint.Server.DiscoveryURLs) != 1 || endpoint.Server.DiscoveryURLs[0] != configured {
			t.Fatalf("GetEndpoints did not preserve the configured URL of %d bytes", len(configured))
		}
	}
}

// A field that is simply not present must be written as a null String, not as
// a zero-length one. The two are distinct on the wire, and a receiver that
// distinguishes them reads a zero-length string as "specified, and empty".
//
// Table 192 says issuedTokenType "may only be specified if TokenType is
// ISSUEDTOKEN", so writing an empty one on an ANONYMOUS policy specifies a
// field the clause forbids. The OPC Foundation's own .NET stack refused the
// endpoint with Bad_IdentityTokenInvalid because of it, and no client of this
// project's own noticed, because its decoder reads null and empty alike.
func TestUnspecifiedEndpointStringsAreWrittenAsNull(t *testing.T) {
	encoder, err := NewEncoder(DefaultBinaryLimits())
	if err != nil {
		t.Fatal(err)
	}
	encoder.WriteUserTokenPolicy(UserTokenPolicy{
		PolicyID:  "anonymous",
		TokenType: UserTokenTypeAnonymous,
	})
	encoded, err := encoder.Bytes()
	if err != nil {
		t.Fatal(err)
	}

	decoder, err := NewDecoder(encoded, DefaultBinaryLimits())
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := decoder.ReadString(); err != nil { // policyId
		t.Fatal(err)
	}
	if _, err := decoder.ReadInt32(); err != nil { // tokenType
		t.Fatal(err)
	}
	for _, field := range []string{"issuedTokenType", "issuerEndpointUrl", "securityPolicyUri"} {
		value, isNull, readErr := decoder.ReadString()
		if readErr != nil {
			t.Fatal(readErr)
		}
		if !isNull {
			t.Fatalf("%s was written as a %d byte string, want null", field, len(value))
		}
	}
}

// The same rule for the two ApplicationDescription fields the clause calls out
// as null-or-empty when they do not apply.
func TestUnspecifiedApplicationDescriptionStringsAreWrittenAsNull(t *testing.T) {
	encoder, err := NewEncoder(DefaultBinaryLimits())
	if err != nil {
		t.Fatal(err)
	}
	encoder.WriteApplicationDescription(ApplicationDescription{
		ApplicationURI:  "urn:example:adapter",
		ProductURI:      "urn:example:adapter",
		ApplicationName: LocalizedText{Text: "Adapter"},
		ApplicationType: ApplicationTypeServer,
		DiscoveryURLs:   []string{"opc.tcp://127.0.0.1:4840"},
	})
	encoded, err := encoder.Bytes()
	if err != nil {
		t.Fatal(err)
	}

	decoder, err := NewDecoder(encoded, DefaultBinaryLimits())
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"applicationUri", "productUri"} {
		if _, isNull, readErr := decoder.ReadString(); readErr != nil {
			t.Fatal(readErr)
		} else if isNull {
			t.Fatalf("%s was written as null", field)
		}
	}
	if _, err := decoder.ReadLocalizedText(); err != nil {
		t.Fatal(err)
	}
	if _, err := decoder.ReadInt32(); err != nil { // applicationType
		t.Fatal(err)
	}
	for _, field := range []string{"gatewayServerUri", "discoveryProfileUri"} {
		if _, isNull, readErr := decoder.ReadString(); readErr != nil {
			t.Fatal(readErr)
		} else if !isNull {
			t.Fatalf("%s was written as an empty string, want null", field)
		}
	}
}
