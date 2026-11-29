package opcua

import (
	"context"
	"strings"
	"testing"
)

func TestConfiguredSourceFolderBrowseNameRespectsQualifiedNameBounds(t *testing.T) {
	const fallbackName = "Source"
	boundaryName := strings.Repeat("설", 512)
	cases := []struct {
		name       string
		configured string
		browseName string
		numeric    bool
	}{
		{name: "ordinary", configured: "공장. A ", browseName: "공장. A "},
		{name: "unicode boundary", configured: boundaryName, browseName: boundaryName},
		{name: "over name bound", configured: boundaryName + "비", browseName: fallbackName},
		{name: "over identifier bound", configured: strings.Repeat("x", 4097), browseName: fallbackName, numeric: true},
		{name: "C0 control", configured: "Plant\tA", browseName: fallbackName, numeric: true},
		{name: "C1 control", configured: "Plant\u0085A", browseName: fallbackName, numeric: true},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			space := addressSpaceWithSourceName(t, test.configured)
			id := space.SourceFolderID()
			wantID := StringNodeID(AdapterNamespaceIndex, test.configured)
			if test.numeric {
				wantID = NumericNodeID(AdapterNamespaceIndex, 1)
			}
			if !id.Equal(wantID) {
				t.Fatal("source folder did not keep the expected NodeID")
			}
			browse, err := NewBrowseService(space, DefaultBrowseLimits())
			if err != nil {
				t.Fatal(err)
			}
			objects := browseAll(NumericNodeID(0, NodeIDObjectsFolder))
			result, err := browse.Browse(context.Background(), testSession, browseRequest(objects), channelEpoch)
			if err != nil || len(result.Results) != 1 || result.Results[0].StatusCode != StatusGood {
				t.Fatalf("Browse of Objects failed: %v", err)
			}
			found := false
			for _, reference := range result.Results[0].References {
				if !reference.NodeID.NodeID.Equal(id) {
					continue
				}
				if reference.BrowseName != (QualifiedName{Namespace: AdapterNamespaceIndex, Name: test.browseName}) {
					t.Error("source folder BrowseName did not match the expected name")
				}
				if reference.DisplayName.Text != test.configured {
					t.Error("source folder DisplayName did not match the configured text")
				}
				found = true
			}
			if !found {
				t.Error("Browse of Objects did not return the source folder")
			}
		})
	}
}
