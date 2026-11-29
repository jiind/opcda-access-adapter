package opcua

import (
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jiind/opcda-access-adapter/internal/opcda"
)

func TestBranchIdentifiersPreserveSourcePathAndItemID(t *testing.T) {
	for _, path := range [][]string{
		{"Zone 1", "Rack/2?"},
		{"Area\x1fCell", "센서 %2F"},
		{"Area\x1eCell"},
	} {
		item := opcda.DAItemID("Vendor/Area%2F?센서\x1e")
		id := BranchNodeID(path, &item)
		if strings.ContainsFunc(id.StringID, unicode.IsControl) {
			t.Error("published branch identifier contains a Unicode control character")
		}
		if actual, ok := PathForNode(id); !ok || !slices.Equal(actual, path) {
			t.Errorf("branch path = %q, want %q", actual, path)
		}
		if actual, ok := BranchItemIDForNode(id); !ok || actual != item {
			t.Errorf("branch ItemID = %q, want %q", actual, item)
		}
	}
	if branchPathKey([]string{"Area\x1fCell"}) == branchPathKey([]string{"Area", "Cell"}) {
		t.Error("one DA browse name shares an index key with two path segments")
	}
}

func TestLongBranchIdentifiersStillBrowseTheExactPath(t *testing.T) {
	runtime := newBrowsingRuntime()
	segment := strings.Repeat("Line", 120)
	branchItem := opcda.DAItemID("Vendor/Deep branch")
	var path []string
	for depth := range 10 {
		entry := opcda.BrowseEntry{Kind: opcda.BrowseEntryBranch, Name: segment}
		if depth == 9 {
			entry.ItemID = &branchItem
		}
		runtime.setEntries(path, []opcda.BrowseEntry{entry})
		path = append(path, segment)
	}
	item := ItemNodeID("Fixture/Sensor")
	runtime.setEntries(path, []opcda.BrowseEntry{{
		Kind: opcda.BrowseEntryItem, Name: "Sensor", ItemID: itemID("Fixture/Sensor"),
	}})
	browse, space := testRefreshBrowse(t, runtime)
	parent := space.SourceFolderID()
	for depth := range path {
		var sourceID *opcda.DAItemID
		if depth == len(path)-1 {
			sourceID = &branchItem
		}
		id := BranchNodeID(path[:depth+1], sourceID)
		requireBrowseTarget(t, browseAt(t, browse, parent, 0), id)
		if utf8.RuneCountInString(id.StringID) > 4096 {
			t.Errorf("branch at depth %d has a NodeID longer than 4096 characters", depth+1)
		}
		parent = id
	}
	if actual, ok := BranchItemIDForNode(parent); !ok || actual != branchItem {
		t.Errorf("long branch ItemID = %q, want %q", actual, branchItem)
	}
	requireBrowseTarget(t, browseAt(t, browse, parent, 0), item)
}

func TestLegacyBranchIdentifierUsesTheCurrentDAItemID(t *testing.T) {
	runtime := newBrowsingRuntime()
	line := []string{"Line"}
	cell := []string{"Line", "Cell"}
	runtime.setEntries(nil, []opcda.BrowseEntry{{
		Kind: opcda.BrowseEntryBranch, Name: "Line",
	}})
	runtime.setEntries(line, []opcda.BrowseEntry{{
		Kind: opcda.BrowseEntryBranch, Name: "Cell", ItemID: itemID("Vendor.Cell"),
	}})
	runtime.setEntries(cell, []opcda.BrowseEntry{{
		Kind: opcda.BrowseEntryItem, Name: "Sensor", ItemID: itemID("Fixture/Sensor"),
	}})
	browse, space := testRefreshBrowse(t, runtime)
	lineID := BranchNodeID(line, nil)
	cellID := BranchNodeID(cell, itemID("Vendor.Cell"))
	legacy := StringNodeID(AdapterNamespaceIndex, "branch:Line\x1fCell\x1eVendor.Cell")
	requireBrowseTarget(t, browseAt(t, browse, space.SourceFolderID(), 0), lineID)
	requireBrowseTarget(t, browseAt(t, browse, lineID, 0), cellID)
	requireBrowseTarget(t, browseAt(t, browse, legacy, 0), ItemNodeID("Fixture/Sensor"))
	if node, ok := space.Node(legacy); !ok || !node.ID.Equal(cellID) {
		t.Fatal("the legacy identifier did not resolve to the published branch")
	}

	runtime.setEntries(line, []opcda.BrowseEntry{{
		Kind: opcda.BrowseEntryBranch, Name: "Cell", ItemID: itemID("Vendor.NewCell"),
	}})
	requireBrowseTarget(t, browseAt(t, browse, lineID, time.Minute), BranchNodeID(cell, itemID("Vendor.NewCell")))
	if result := browseAt(t, browse, legacy, time.Minute); result.StatusCode != StatusBadNodeIdUnknown {
		t.Errorf("legacy identifier for the previous branch returned %s", result.StatusCode.Hex())
	}
}
