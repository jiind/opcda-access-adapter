package opcua

import (
	"net/url"
	"strings"

	"github.com/jiind/opcda-access-adapter/internal/opcda"
)

const (
	itemNodePrefix        = "item:"
	escapedItemNodePrefix = "item-id:"
)

// ItemNodeID addresses the exact DA ItemID directly, including when the
// caller has no Browse capability. The published node may use a bounded
// identifier for the same item.
func ItemNodeID(itemID opcda.DAItemID) NodeID {
	return StringNodeID(AdapterNamespaceIndex, itemNodePrefix+string(itemID))
}

func publishedItemNodeID(itemID opcda.DAItemID) NodeID {
	direct := ItemNodeID(itemID)
	if stringNodeIdentifierInBounds(direct.StringID) {
		return direct
	}
	return StringNodeID(AdapterNamespaceIndex,
		boundedEscapedText(string(itemID), escapedItemNodePrefix, maxStringNodeIDCharacters))
}

func directItemBrowseName(itemID opcda.DAItemID) QualifiedName {
	name := string(itemID)
	if !qualifiedNameTextWithinBounds(name) {
		name = boundedEscapedText(name, escapedItemNodePrefix, maxQualifiedNameCharacters)
	}
	return QualifiedName{Namespace: AdapterNamespaceIndex, Name: name}
}

// ItemIDForNode decodes an exact direct or escaped DA ItemID. A long published
// NodeID resolves its ItemID through the materialized address space.
func ItemIDForNode(id NodeID) (opcda.DAItemID, bool) {
	if id.Namespace != AdapterNamespaceIndex || id.Type != NodeIDTypeString {
		return "", false
	}
	if direct, found := strings.CutPrefix(id.StringID, itemNodePrefix); found {
		return opcda.DAItemID(direct), direct != ""
	}
	encoded, found := strings.CutPrefix(id.StringID, escapedItemNodePrefix)
	if !found || encoded == "" || strings.HasPrefix(encoded, "#") {
		return "", false
	}
	itemID, err := url.PathUnescape(encoded)
	return opcda.DAItemID(itemID), err == nil
}
