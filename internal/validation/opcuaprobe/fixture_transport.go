package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"reflect"

	"github.com/jiind/opcda-access-adapter/internal/opcua"
)

func (c *client) validateTransportReactivation(ctx context.Context, token opcua.ChannelSecurityToken, session opcua.NodeID, helloURL string) (err error) {
	defer func() { _ = c.conn.Close() }()
	target := opcua.ItemNodeID("Test/Float")
	before, err := c.readDataValue(token, session, target, opcua.AttributeValue, opcua.TimestampsBoth, 70)
	if err != nil {
		return err
	}
	expected, ok := before.Value.Value.(float32)
	if before.Status.IsBad() || !ok || before.Value.Type != opcua.BuiltInFloat || before.SourceTimestamp.IsZero() {
		return fmt.Errorf("transport reactivation target did not provide a usable timestamped Float")
	}
	subscription, err := c.createSubscription(token, session, 1, 0)
	if err != nil {
		return err
	}
	id := subscription.SubscriptionID
	defer func() {
		err = errors.Join(err, c.deleteSubscription(token, session, id))
		if err == nil {
			fmt.Println("OPCUA_REAL_DA_TRANSPORT_REACTIVATION_PASS newChannel=true sameSession=true republish=true pendingDelivered=true subscriptionDeleted=true valuesLogged=false")
		}
	}()

	const firstHandle, secondHandle = 4260, 4261
	created, err := c.createMonitoredItems(token, session, id, opcua.TimestampsBoth,
		monitoredTarget{node: target, handle: firstHandle},
		monitoredTarget{node: target, handle: secondHandle})
	if err != nil {
		return err
	}
	for _, item := range created {
		if item.StatusCode != opcua.StatusGood || item.MonitoredItemID == 0 {
			return fmt.Errorf("create transport reactivation monitor returned %s", item.StatusCode.Hex())
		}
	}
	first, err := c.awaitSingleNotification(ctx, token, session, id)
	if err != nil {
		return err
	}
	message := first.NotificationMessage
	initial := message.Notifications[0]
	if !first.MoreNotifications || message.SequenceNumber != 1 ||
		initial.Value.Status.IsBad() || initial.Value.Value.Value != expected ||
		(initial.ClientHandle != firstHandle && initial.ClientHandle != secondHandle) {
		return fmt.Errorf("initial transport reactivation Publish did not leave one usable notification pending")
	}

	replacement, newToken, err := c.reactivateTransport(ctx, token, session, helloURL)
	if err != nil {
		return err
	}
	c, token = replacement, newToken
	replayed, err := c.republish(token, session, id, message.SequenceNumber)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(replayed, message) {
		return fmt.Errorf("Republish after reactivation changed the unacknowledged notification")
	}

	next, err := c.awaitSingleNotification(ctx, token, session, id)
	if err != nil {
		return err
	}
	pending := next.NotificationMessage.Notifications[0]
	if next.MoreNotifications || next.NotificationMessage.SequenceNumber != 2 ||
		pending.Value.Status.IsBad() || pending.Value.Value.Value != expected ||
		(pending.ClientHandle != firstHandle && pending.ClientHandle != secondHandle) ||
		pending.ClientHandle == initial.ClientHandle {
		return fmt.Errorf("Publish after reactivation did not deliver the pending notification")
	}
	return nil
}

func (c *client) reactivateTransport(ctx context.Context, token opcua.ChannelSecurityToken, session opcua.NodeID, helloURL string) (*client, opcua.ChannelSecurityToken, error) {
	var zero opcua.ChannelSecurityToken
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", c.conn.RemoteAddr().String())
	if err != nil {
		return nil, zero, fmt.Errorf("dial replacement OPC UA connection: %w", err)
	}
	activated := false
	defer func() {
		if !activated {
			_ = conn.Close()
		}
	}()
	if deadline, ok := ctx.Deadline(); ok {
		if err := conn.SetDeadline(deadline); err != nil {
			return nil, zero, err
		}
	}
	if err := c.conn.Close(); err != nil {
		return nil, zero, fmt.Errorf("close the original OPC UA connection: %w", err)
	}
	replacement := &client{conn: conn, limits: c.limits, buffer: c.buffer, policyURI: c.policyURI}
	if _, err := replacement.hello(helloURL); err != nil {
		return nil, zero, err
	}
	newToken, err := replacement.openChannel(60_000)
	if err != nil {
		return nil, zero, err
	}
	if newToken.SecureChannelID == 0 || newToken.SecureChannelID == token.SecureChannelID {
		return nil, zero, fmt.Errorf("the replacement connection did not obtain a new SecureChannel")
	}
	if err := replacement.activateSession(newToken, session); err != nil {
		return nil, zero, err
	}
	activated = true
	return replacement, newToken, nil
}

func (c *client) republish(token opcua.ChannelSecurityToken, session opcua.NodeID, subscription, sequence uint32) (opcua.NotificationMessage, error) {
	const handle = 71
	encoder, err := opcua.NewEncoder(c.limits)
	if err != nil {
		return opcua.NotificationMessage{}, err
	}
	encoder.WriteRepublishRequest(opcua.RepublishRequest{
		Header:                   requestHeader(session, handle),
		SubscriptionID:           subscription,
		RetransmitSequenceNumber: sequence,
	})
	body, err := encoder.Bytes()
	if err != nil {
		return opcua.NotificationMessage{}, err
	}
	identifier, decoder, err := c.call(token, handle, body)
	if err != nil {
		return opcua.NotificationMessage{}, fmt.Errorf("republish after reactivation: %w", err)
	}
	if identifier != opcua.RepublishResponseEncodingID {
		return opcua.NotificationMessage{}, fmt.Errorf("Republish answered with service %d", identifier)
	}
	response, err := decoder.ReadRepublishResponse()
	if err != nil {
		return opcua.NotificationMessage{}, err
	}
	if response.Header.ServiceResult != opcua.StatusGood || response.Header.RequestHandle != handle {
		return opcua.NotificationMessage{}, fmt.Errorf("Republish returned status %s and handle %d",
			response.Header.ServiceResult.Hex(), response.Header.RequestHandle)
	}
	return response.NotificationMessage, nil
}
