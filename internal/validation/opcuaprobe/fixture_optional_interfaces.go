package main

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/jiind/opcda-access-adapter/internal/opcua"
	"github.com/jiind/opcda-access-adapter/internal/validation/fixture"
)

type browseStatusError opcua.StatusCode

func (e browseStatusError) Error() string {
	return fmt.Sprintf("browse returned %s", opcua.StatusCode(e).Hex())
}

func (c *client) validateOptionalInterfaces(ctx context.Context, token opcua.ChannelSecurityToken,
	session opcua.NodeID, profile fixture.OptionalInterfaceProfile) error {
	const itemID = "Test/Float"
	node := opcua.ItemNodeID(itemID)
	items, browseErr := c.waitForSourceItems(token, session)
	if profile == fixture.NoBrowseProperties {
		if !errors.Is(browseErr, browseStatusError(opcua.StatusBadServiceUnsupported)) {
			return fmt.Errorf("OPC UA source Browse returned %v, want Bad_ServiceUnsupported", browseErr)
		}
	} else if browseErr != nil || !slices.ContainsFunc(items, node.Equal) {
		return fmt.Errorf("OPC UA Browse of the synchronous fixture did not expose the known item")
	}

	status, initial, err := c.readAttributeValue(token, session, node, opcua.AttributeValue, 80)
	if err != nil {
		return err
	}
	original, ok := initial.Value.(float32)
	if status != opcua.StatusGood || initial.Type != opcua.BuiltInFloat || !ok {
		return fmt.Errorf("known ItemID Read returned %s or an unexpected type", status.Hex())
	}

	if profile == fixture.NoBrowseProperties {
		references, err := c.browse(token, session, node, 81)
		if err != nil {
			return err
		}
		hasProperty := opcua.NumericNodeID(0, opcua.NodeIDHasProperty)
		if slices.ContainsFunc(references, func(ref opcua.ReferenceDescription) bool { return ref.ReferenceTypeID.Equal(hasProperty) }) {
			return fmt.Errorf("OPC UA exposed property references on an item without the DA interface")
		}
		rawProperty := opcua.OtherPropertyNodeID(itemID, 6)
		status, value, err := c.readAttributeValue(token, session, rawProperty, opcua.AttributeValue, 82)
		if err != nil || status != opcua.StatusBadServiceUnsupported || !value.IsNull() {
			return fmt.Errorf("known DA property Read returned %s, want Bad_ServiceUnsupported with no value", status.Hex())
		}
		if err := c.subscriptionScenario(ctx, token, session, []opcua.NodeID{node}); err != nil {
			return err
		}
	} else {
		if _, err := c.validateItemProperties(token, session, items); err != nil {
			return err
		}
		if err := c.checkUnsupportedMonitor(token, session, node); err != nil {
			return err
		}
		if err := c.writeFloat(token, session, node, original); err != nil {
			return err
		}
	}
	status, restored, err := c.readAttributeValue(token, session, node, opcua.AttributeValue, 83)
	if err != nil || status != opcua.StatusGood || restored.Value != original {
		return fmt.Errorf("OPC UA could not read back the known item after Write")
	}
	fmt.Printf("OPCUA_REAL_DA_OPTIONAL_INTERFACES_PASS profile=%s read=true write=true callbacks=%t valuesLogged=false\n",
		profile, profile != fixture.NoCallbacks)
	return nil
}

func (c *client) checkUnsupportedMonitor(token opcua.ChannelSecurityToken, session, node opcua.NodeID) (err error) {
	subscription, err := c.createSubscription(token, session, 0, 0)
	if err != nil {
		return err
	}
	id := subscription.SubscriptionID
	defer func() { err = errors.Join(err, c.deleteSubscription(token, session, id)) }()
	monitors, err := c.createMonitoredItems(token, session, id, opcua.TimestampsNeither, monitoredTarget{node: node, handle: 80})
	if err != nil {
		return err
	}
	if monitors[0].StatusCode != opcua.StatusBadServiceUnsupported || monitors[0].MonitoredItemID != 0 {
		return fmt.Errorf("monitored item creation returned %s, want Bad_ServiceUnsupported and no item ID", monitors[0].StatusCode.Hex())
	}
	return nil
}
