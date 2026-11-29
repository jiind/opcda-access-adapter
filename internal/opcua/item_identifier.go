package opcua

import (
	"crypto/sha256"
	"fmt"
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
	return StringNodeID(AdapterNamespaceIndex, escapedItemIdentifier(itemID, maxStringNodeIDCharacters))
}

func directItemBrowseName(itemID opcda.DAItemID) QualifiedName {
	name := string(itemID)
	if !qualifiedNameTextWithinBounds(name) {
		name = escapedItemIdentifier(itemID, maxQualifiedNameCharacters)
	}
	return QualifiedName{Namespace: AdapterNamespaceIndex, Name: name}
}

func escapedItemIdentifier(itemID opcda.DAItemID, maxCharacters int) string {
	identifier := escapedItemNodePrefix + url.PathEscape(string(itemID))
	if len(identifier) <= maxCharacters {
		return identifier
	}
	return fmt.Sprintf("%s#%x", escapedItemNodePrefix, sha256.Sum256([]byte(itemID)))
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
