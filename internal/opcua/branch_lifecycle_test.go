package opcua

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jiind/opcda-access-adapter/internal/opcda"
)

func branchEntry(name, identity string) opcda.BrowseEntry {
	return opcda.BrowseEntry{Kind: opcda.BrowseEntryBranch, Name: name, ItemID: itemID(identity)}
}

func TestRemovedBranchAndDescendantsBecomeUnknown(t *testing.T) {
	runtime := newBrowsingRuntime()
	runtime.connectionGeneration = 1
	linePath := []string{"Line"}
	cellPath := []string{"Line", "Cell"}
	lineID := BranchNodeID(linePath, itemID("Line.id"))
	cellID := BranchNodeID(cellPath, itemID("Cell.id"))
	sensorID := ItemNodeID("Fixture/Sensor")
	sensorEntry := opcda.BrowseEntry{Kind: opcda.BrowseEntryItem, Name: "Sensor", ItemID: itemID("Fixture/Sensor")}
	runtime.setEntries(nil, []opcda.BrowseEntry{branchEntry("Line", "Line.id"), sensorEntry})
	runtime.setEntries(linePath, []opcda.BrowseEntry{branchEntry("Cell", "Cell.id")})
	runtime.setEntries(cellPath, []opcda.BrowseEntry{sensorEntry})
	browse, space := testRefreshBrowse(t, runtime)
	root := space.SourceFolderID()
	requireBrowseTarget(t, browseAt(t, browse, root, 0), lineID)
	requireBrowseTarget(t, browseAt(t, browse, lineID, 40*time.Second), cellID)
	requireBrowseTarget(t, browseAt(t, browse, cellID, 41*time.Second), sensorID)

	runtime.setEntries(nil, []opcda.BrowseEntry{sensorEntry})
	requireBrowseTarget(t, browseAt(t, browse, root, 61*time.Second), sensorID)
	for _, id := range []NodeID{lineID, cellID} {
		if result := browseAt(t, browse, id, 62*time.Second); result.StatusCode != StatusBadNodeIdUnknown {
			t.Errorf("retired branch %s returned %s, want Bad_NodeIdUnknown", id, result.StatusCode.Hex())
		}
		if _, ok := space.Node(id); ok {
			t.Errorf("retired branch %s remains in the address space", id)
		}
	}
	sensor, ok := space.Node(sensorID)
	if !ok {
		t.Fatal("the known DA ItemID disappeared with its branch")
	}
	var linkedToRoot bool
	for _, ref := range sensor.References {
		if !ref.IsForward && ref.TargetID.NodeID.Equal(cellID) {
			t.Error("the DA item still references its retired folder")
		}
		if !ref.IsForward && ref.TargetID.NodeID.Equal(root) {
			linkedToRoot = true
		}
	}
	if !linkedToRoot {
		t.Error("the DA item lost its link to the surviving parent")
	}
	if count := space.SourceNodeCount(); count != 1 {
		t.Errorf("source has %d materialized nodes, want only the item", count)
	}
	if count := browse.populator.BrowsedBranchCount(); count != 1 {
		t.Errorf("cache has %d records, want only the root", count)
	}
}

func TestBranchReplacementReusesRetiredNodeBudget(t *testing.T) {
	runtime := newBrowsingRuntime()
	limits := DefaultPopulationLimits()
	limits.MaxNodes = 2
	populator, space := newTestPopulator(t, runtime, limits)
	ctx := context.Background()
	linePath := []string{"Line"}
	cellPath := []string{"Line", "Cell"}
	oldLine := BranchNodeID(linePath, itemID("previous"))
	oldCell := BranchNodeID(cellPath, itemID("previous.cell"))
	runtime.setEntries(nil, []opcda.BrowseEntry{branchEntry("Line", "previous")})
	runtime.setEntries(linePath, []opcda.BrowseEntry{branchEntry("Cell", "previous.cell")})
	if err := populator.EnsureBranch(ctx, nil, channelEpoch); err != nil {
		t.Fatal(err)
	}
	if err := populator.EnsureBranch(ctx, linePath, channelEpoch); err != nil {
		t.Fatal(err)
	}
	if err := populator.EnsureBranch(ctx, cellPath, channelEpoch); err != nil {
		t.Fatal(err)
	}
	// Refresh an unchanged parent in a new connection before replacing its
	// child. The old descendant still needs to be retired in the new generation.
	runtime.connectionGeneration++
	populator.Invalidate()
	if err := populator.EnsureBranch(ctx, nil, channelEpoch.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	refresh := channelEpoch.Add(62 * time.Second)
	runtime.setEntries(nil, []opcda.BrowseEntry{
		branchEntry("Line", "replacement"),
		branchEntry("Lab", "lab"),
		branchEntry("Office", "office"),
	})
	if err := populator.EnsureBranch(ctx, nil, refresh); err == nil || codecStatus(t, err) != StatusBadTooManyOperations {
		t.Fatalf("oversized replacement returned %v, want Bad_TooManyOperations", err)
	}
	for _, id := range []NodeID{oldLine, oldCell} {
		if _, ok := space.Node(id); !ok {
			t.Fatalf("oversized replacement retired %s", id)
		}
	}
	runtime.setEntries(nil, []opcda.BrowseEntry{branchEntry("Line", "replacement")})
	if err := populator.EnsureBranch(ctx, nil, refresh); err != nil {
		t.Fatalf("replacement at the node limit failed: %v", err)
	}
	for _, id := range []NodeID{oldLine, oldCell} {
		if _, ok := space.Node(id); ok {
			t.Fatalf("replacement left %s behind", id)
		}
	}
	if count := space.SourceNodeCount(); count != 1 {
		t.Fatalf("source has %d materialized nodes, want the replacement branch", count)
	}
}

type delayedBranchBrowse struct {
	*browsingRuntime
	started chan struct{}
	release chan struct{}
	seen    atomic.Bool
}

func (r *delayedBranchBrowse) Browse(ctx context.Context, request opcda.BrowseRequest) (opcda.BrowseResult, error) {
	result, err := r.browsingRuntime.Browse(ctx, request)
	if len(request.Path) == 1 && r.seen.CompareAndSwap(false, true) {
		close(r.started)
		select {
		case <-r.release:
		case <-ctx.Done():
			return opcda.BrowseResult{}, ctx.Err()
		}
	}
	return result, err
}

func TestLateBrowseCannotPopulateReintroducedBranch(t *testing.T) {
	runtime := &delayedBranchBrowse{
		browsingRuntime: newBrowsingRuntime(), started: make(chan struct{}), release: make(chan struct{}),
	}
	defer close(runtime.release)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	limits := DefaultPopulationLimits()
	limits.RefreshInterval = time.Second
	populator, space := newTestPopulator(t, runtime, limits)
	linePath := []string{"Line"}
	line := []opcda.BrowseEntry{branchEntry("Line", "Line.id")}
	runtime.setEntries(nil, line)
	runtime.setEntries(linePath, []opcda.BrowseEntry{{Kind: opcda.BrowseEntryItem, Name: "Old", ItemID: itemID("Old")}})
	if err := populator.EnsureBranch(ctx, nil, channelEpoch); err != nil {
		t.Fatal(err)
	}
	oldResult := make(chan error, 1)
	go func() { oldResult <- populator.EnsureBranch(ctx, linePath, channelEpoch) }()
	select {
	case <-runtime.started:
	case <-ctx.Done():
		t.Fatal("the original Browse did not obtain its result")
	}
	runtime.setEntries(nil, nil)
	if err := populator.EnsureBranch(ctx, nil, channelEpoch.Add(2*time.Second)); err != nil {
		t.Fatal(err)
	}
	runtime.setEntries(nil, line)
	runtime.setEntries(linePath, []opcda.BrowseEntry{{Kind: opcda.BrowseEntryItem, Name: "New", ItemID: itemID("New")}})
	if err := populator.EnsureBranch(ctx, nil, channelEpoch.Add(4*time.Second)); err != nil {
		t.Fatal(err)
	}
	newCtx, cancelNew := context.WithTimeout(ctx, time.Second)
	defer cancelNew()
	if err := populator.EnsureBranch(newCtx, linePath, channelEpoch.Add(4*time.Second)); err != nil {
		t.Fatalf("fresh Browse was blocked by an earlier presence of the branch: %v", err)
	}
	select {
	case runtime.release <- struct{}{}:
	case <-ctx.Done():
		t.Fatal("the original Browse expired before its result was released")
	}
	if err := <-oldResult; err == nil || codecStatus(t, err) != StatusBadNodeIdUnknown {
		t.Fatalf("the earlier Browse returned %v, want Bad_NodeIdUnknown", err)
	}
	if _, ok := space.Node(ItemNodeID("Old")); ok {
		t.Fatal("a result from the removed branch populated the new branch")
	}
	if _, ok := space.Node(ItemNodeID("New")); !ok {
		t.Fatal("the reintroduced branch did not receive its current item")
	}
}
