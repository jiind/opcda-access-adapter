package opcda

import "time"

// DAItemID is the exact source identifier. No trimming, case conversion, or
// delimiter normalization is allowed anywhere in the adapter.
type DAItemID string

type DADataSource string

const (
	DADataSourceDevice DADataSource = "device"
	DADataSourceCache  DADataSource = "cache"
)

type DAAccessRights struct {
	Raw   uint32 `json:"raw"`
	Read  bool   `json:"read"`
	Write bool   `json:"write"`
}

// DAValue represents a scalar value copied out of a COM VARIANT. Value holds
// a width-preserving Go scalar (for example int16, float32, uint64, string),
// never a normalized common model value.
type DAValue struct {
	ItemID           DAItemID
	VarType          DAVarType
	Value            any
	QualityRaw       uint16
	Timestamp        time.Time
	TimestampPresent bool
	HRESULT          HRESULT
	AccessRights     *DAAccessRights
}

type ReadRequest struct {
	Items  []DAItemID
	Source DADataSource
}

// DASampleMetadata is the Quality and source time of an item sample.
type DASampleMetadata struct {
	QualityRaw       uint16
	Timestamp        time.Time
	TimestampPresent bool
}

// ItemRegistrationVersion orders the metadata returned by successful AddItems
// calls on the DA thread. A zero sequence means no version was supplied.
type ItemRegistrationVersion struct {
	ConnectionGeneration uint64
	Sequence             uint64
}

type ReadResult struct {
	ItemID         DAItemID
	Value          *DAValue
	VarType        *DAVarType
	CanonicalType  *DAVarType
	AccessRights   *DAAccessRights
	HRESULT        HRESULT
	HRESULTPresent bool
	ErrorCode      string

	RegistrationVersion ItemRegistrationVersion
	// UndecodedSample is set when DA returned a sample but decoding its value failed.
	UndecodedSample *DASampleMetadata
}

// SourceSampleMetadata returns available metadata independently of the value.
func (result ReadResult) SourceSampleMetadata() (DASampleMetadata, bool) {
	if result.HRESULTPresent && result.HRESULT.Failed() {
		return DASampleMetadata{}, false
	}
	if value := result.Value; value != nil {
		return DASampleMetadata{
			QualityRaw: value.QualityRaw, Timestamp: value.Timestamp, TimestampPresent: value.TimestampPresent,
		}, true
	}
	if result.UndecodedSample != nil {
		return *result.UndecodedSample, true
	}
	return DASampleMetadata{}, false
}

type BrowseFilter string

const (
	BrowseFilterAll    BrowseFilter = "all"
	BrowseFilterBranch BrowseFilter = "branch"
	BrowseFilterItem   BrowseFilter = "item"
)

type BrowseRequest struct {
	Path   []string
	Filter BrowseFilter
}

type BrowseEntryKind string

const (
	BrowseEntryBranch BrowseEntryKind = "branch"
	BrowseEntryItem   BrowseEntryKind = "item"
)

type BrowseEntry struct {
	Kind          BrowseEntryKind
	Name          string
	ItemID        *DAItemID
	CanonicalType *DAVarType
	AccessRights  *DAAccessRights
}

type BrowseResult struct {
	Path    []string
	Entries []BrowseEntry
}

type WriteItem struct {
	ItemID  DAItemID
	VarType DAVarType
	Value   any
	// RequiredConnectionGeneration binds an ItemID resolved through discovery
	// to that connection. Zero allows a direct ItemID on the active connection.
	RequiredConnectionGeneration uint64
}

type WriteResult struct {
	ItemID         DAItemID
	HRESULT        HRESULT
	HRESULTPresent bool
	ErrorCode      string

	// A version identifies the registration that supplied these fields.
	CanonicalType       DAVarType
	AccessRights        DAAccessRights
	RegistrationVersion ItemRegistrationVersion
}
