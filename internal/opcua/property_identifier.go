package opcua

import (
	"crypto/sha256"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/jiind/opcda-access-adapter/internal/opcda"
)

const (
	propertyNodePrefix          = "property:"
	otherPropertyNodePrefix     = "daproperty:"
	legacyPropertyNodeSeparator = "\x1f"
)

// ItemPropertyNodeID identifies a property described in Part 8 Table A.1.
func ItemPropertyNodeID(itemID opcda.DAItemID, browseName string) NodeID {
	return propertyNodeID(propertyNodePrefix+browseName, itemID)
}

// OtherPropertyNodeID identifies a vendor property by its source PropertyID.
func OtherPropertyNodeID(itemID opcda.DAItemID, id opcda.PropertyID) NodeID {
	return propertyNodeID(otherPropertyNodePrefix+strconv.FormatUint(uint64(id), 10), itemID)
}

// The property name or number precedes the escaped owner. Long identities
// use a digest, and their discovered nodes carry the exact property binding.
func propertyNodeID(property string, itemID opcda.DAItemID) NodeID {
	identifier := property + "/" + url.PathEscape(string(itemID))
	if len(identifier) > maxStringNodeIDCharacters {
		identifier = fmt.Sprintf("%s/#%x", property, sha256.Sum256([]byte(identifier)))
	}
	return StringNodeID(AdapterNamespaceIndex, identifier)
}

// ItemPropertyForNode decodes a self-describing Table A.1 property identifier.
func ItemPropertyForNode(id NodeID) (opcda.DAItemID, itemPropertyBinding, bool) {
	name, itemID, ok := propertyIdentifierParts(id, propertyNodePrefix)
	if !ok {
		return "", itemPropertyBinding{}, false
	}
	binding, ok := bindingForBrowseName(name)
	if !ok {
		return "", itemPropertyBinding{}, false
	}
	return itemID, binding, true
}

// OtherPropertyForNode decodes a self-describing vendor property identifier.
func OtherPropertyForNode(id NodeID) (opcda.DAItemID, opcda.PropertyID, bool) {
	identifier, itemID, ok := propertyIdentifierParts(id, otherPropertyNodePrefix)
	if !ok {
		return "", 0, false
	}
	parsed, err := strconv.ParseUint(identifier, 10, 32)
	if err != nil {
		return "", 0, false
	}
	return itemID, opcda.PropertyID(parsed), true
}

func propertyIdentifierParts(id NodeID, prefix string) (string, opcda.DAItemID, bool) {
	if id.Namespace != AdapterNamespaceIndex || id.Type != NodeIDTypeString {
		return "", "", false
	}
	rest, found := strings.CutPrefix(id.StringID, prefix)
	if !found {
		return "", "", false
	}
	if property, owner, legacy := strings.Cut(rest, legacyPropertyNodeSeparator); legacy {
		return property, opcda.DAItemID(owner), owner != ""
	}
	property, encoded, found := strings.Cut(rest, "/")
	if !found || encoded == "" || strings.HasPrefix(encoded, "#") {
		return "", "", false
	}
	owner, err := url.PathUnescape(encoded)
	return property, opcda.DAItemID(owner), err == nil
}

func legacyPropertyAlias(id NodeID) (NodeID, bool) {
	if strings.Contains(id.StringID, legacyPropertyNodeSeparator) {
		if owner, binding, ok := ItemPropertyForNode(id); ok {
			return ItemPropertyNodeID(owner, binding.BrowseName), true
		}
		if owner, property, ok := OtherPropertyForNode(id); ok {
			return OtherPropertyNodeID(owner, property), true
		}
	}
	return NodeID{}, false
}
