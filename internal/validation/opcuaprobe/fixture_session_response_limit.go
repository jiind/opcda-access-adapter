package main

import (
	"errors"
	"fmt"
	"slices"

	"github.com/jiind/opcda-access-adapter/internal/opcua"
)

func expectResponseLimitFault(err error, handle uint32) error {
	var fault *serviceFaultError
	if !errors.As(err, &fault) || fault.header.ServiceResult != opcua.StatusBadResponseTooLarge || fault.header.RequestHandle != handle {
		return fmt.Errorf("request %d did not return the expected Bad_ResponseTooLarge ServiceFault: %v", handle, err)
	}
	return nil
}

func (c *client) validateSessionResponseLimit(token opcua.ChannelSecurityToken, endpointURL string, unrestricted opcua.NodeID, items []opcua.NodeID) error {
	index := slices.IndexFunc(items, func(node opcua.NodeID) bool { return node.StringID == "Test/Int32" })
	if index < 0 {
		return fmt.Errorf("the fixture did not expose the Int32 item")
	}
	target := items[index]
	// Send enough failing requests to fill the default session registry if
	// an unsent session leaks. Each still fits the socket's Hello limit.
	const refusedCreations = 8
	for attempt := 0; attempt < refusedCreations; attempt++ {
		_, err := c.createSession(token, endpointURL, 128)
		if err := expectResponseLimitFault(err, 3); err != nil {
			return fmt.Errorf("small CreateSession limit on attempt %d: %w", attempt+1, err)
		}
	}
	limited, err := c.createSession(token, endpointURL, 1_024)
	if err != nil {
		return err
	}
	if err := c.activateSession(token, limited); err != nil {
		return err
	}

	// One value fits. A hundred values with timestamps exceed 1024 bytes
	// within the fixture configuration's 100-node Read limit.
	const largeReadHandle = 701
	err = c.readResponseLimitBatch(token, limited, target, largeReadHandle, 100)
	if err := expectResponseLimitFault(err, largeReadHandle); err != nil {
		return err
	}
	if err := c.readResponseLimitBatch(token, limited, target, 702, 1); err != nil {
		return fmt.Errorf("small Read on the same session: %w", err)
	}
	if err := c.readResponseLimitBatch(token, unrestricted, target, 703, 100); err != nil {
		return fmt.Errorf("large Read on the other session: %w", err)
	}
	fmt.Printf("OPCUA_SESSION_RESPONSE_LIMIT_PASS refusedCreations=%d largeReadRefused=true smallerRead=true independentSession=true valuesLogged=false\n", refusedCreations)
	return nil
}

func (c *client) readResponseLimitBatch(token opcua.ChannelSecurityToken, session, target opcua.NodeID, handle uint32, count int) error {
	encoder, err := opcua.NewEncoder(c.limits)
	if err != nil {
		return err
	}
	encoder.WriteReadRequest(opcua.ReadRequest{
		Header:             requestHeader(session, handle),
		TimestampsToReturn: opcua.TimestampsBoth,
		NodesToRead:        slices.Repeat([]opcua.ReadValueID{{NodeID: target, AttributeID: opcua.AttributeValue}}, count),
	})
	request, err := encoder.Bytes()
	if err != nil {
		return err
	}
	identifier, decoder, err := c.call(token, handle, request)
	if err != nil {
		return err
	}
	if identifier != opcua.ReadResponseEncodingID {
		return fmt.Errorf("Read answered with service %d", identifier)
	}
	response, err := decoder.ReadReadResponse()
	if err != nil {
		return err
	}
	if response.Header.RequestHandle != handle || response.Header.ServiceResult != opcua.StatusGood || len(response.Results) != count {
		return fmt.Errorf("Read did not return %d results with the original request handle", count)
	}
	for _, result := range response.Results {
		if result.Status != opcua.StatusGood || result.Value.Type != opcua.BuiltInInt32 || result.ServerTimestamp.IsZero() {
			return fmt.Errorf("Read did not return a usable timestamped Int32 result")
		}
	}
	return nil
}
