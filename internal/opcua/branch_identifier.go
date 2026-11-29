package opcua

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jiind/opcda-access-adapter/internal/opcda"
)

const (
	branchNodePrefix          = "branch:"
	branchPathNodePrefix      = "branch-path:"
	legacyBranchPathSeparator = "\x1f"
	legacyBranchItemSeparator = "\x1e"
	maxStringNodeIDCharacters = 4096
)

// branchPathKey escapes each segment independently, so a DA name containing
// a separator remains a single segment. The source folder has an empty path.
func branchPathKey(path []string) string {
	var key strings.Builder
	for _, segment := range path {
		key.WriteByte('/')
		key.WriteString(url.PathEscape(segment))
	}
	return key.String()
}

// BranchNodeID identifies a DA branch by its exact browse path and optional
// GetItemID result. Short, unnamed single segments keep their string
// identifier. For a long identifier the address space keeps the exact path
// alongside its stable digest.
func BranchNodeID(path []string, itemID *opcda.DAItemID) NodeID {
	if len(path) == 0 {
		return NodeID{}
	}
	named := itemID != nil && *itemID != ""
	if len(path) == 1 && !named {
		identifier := branchNodePrefix + path[0]
		if utf8.ValidString(identifier) && utf8.RuneCountInString(identifier) <= maxStringNodeIDCharacters &&
			!strings.ContainsFunc(identifier, unicode.IsControl) {
			return StringNodeID(AdapterNamespaceIndex, identifier)
		}
	}
	var itemSuffix string
	if named {
		itemSuffix = "?" + url.PathEscape(string(*itemID))
	}
	identifier := branchPathNodePrefix + branchPathKey(path) + itemSuffix
	if len(identifier) > maxStringNodeIDCharacters {
		identifier = fmt.Sprintf("%s#%x", branchPathNodePrefix, sha256.Sum256([]byte(identifier)))
		if len(identifier)+len(itemSuffix) <= maxStringNodeIDCharacters {
			identifier += itemSuffix
		}
	}
	return StringNodeID(AdapterNamespaceIndex, identifier)
}

// PathForNode decodes a self-describing branch identifier. Browse also
// supports long branch identifiers through the address space's stored path.
func PathForNode(id NodeID) ([]string, bool) {
	path, _ := branchIdentifierParts(id)
	return path, len(path) != 0
}

// BranchItemIDForNode returns the exact source ItemID when it fits in the
// identifier. The address space also retains it on the branch itself.
func BranchItemIDForNode(id NodeID) (opcda.DAItemID, bool) {
	_, itemID := branchIdentifierParts(id)
	return itemID, itemID != ""
}

func branchIdentifierParts(id NodeID) ([]string, opcda.DAItemID) {
	if id.Namespace != AdapterNamespaceIndex || id.Type != NodeIDTypeString {
		return nil, ""
	}
	encoded, found := strings.CutPrefix(id.StringID, branchPathNodePrefix)
	if !found {
		return legacyBranchIdentifierParts(id)
	}
	route, item, _ := strings.Cut(encoded, "?")
	itemID, err := url.PathUnescape(item)
	if err != nil {
		return nil, ""
	}
	if digest, found := strings.CutPrefix(route, "#"); found && len(digest) == 2*sha256.Size {
		if _, err := hex.DecodeString(digest); err == nil {
			return nil, opcda.DAItemID(itemID)
		}
	}
	route, found = strings.CutPrefix(route, "/")
	if !found {
		return nil, ""
	}
	path := strings.Split(route, "/")
	for index, segment := range path {
		decoded, err := url.PathUnescape(segment)
		if err != nil || decoded == "" {
			return nil, ""
		}
		path[index] = decoded
	}
	return path, opcda.DAItemID(itemID)
}

func legacyBranchIdentifierParts(id NodeID) ([]string, opcda.DAItemID) {
	if id.Namespace != AdapterNamespaceIndex || id.Type != NodeIDTypeString {
		return nil, ""
	}
	encoded, found := strings.CutPrefix(id.StringID, branchNodePrefix)
	if !found {
		return nil, ""
	}
	route, itemID, _ := strings.Cut(encoded, legacyBranchItemSeparator)
	if route == "" {
		return nil, ""
	}
	return strings.Split(route, legacyBranchPathSeparator), opcda.DAItemID(itemID)
}
