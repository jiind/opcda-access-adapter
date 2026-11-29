package opcua

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jiind/opcda-access-adapter/internal/opcda"
)

// The address space maps the DA source onto UA nodes. Design §35.2 fixes the
// identity rules and this implementation follows them exactly: the exact DA
// ItemID is the node identity, names come from what DA Browse returned, and no
// ItemID is ever reconstructed by guessing a server's delimiter.

// NodeClass values from OPC 10000-6. They are a bit mask, which is why Browse
// filters them with a mask rather than an equality test.
type NodeClass uint32

const (
	NodeClassUnspecified   NodeClass = 0
	NodeClassObject        NodeClass = 1
	NodeClassVariable      NodeClass = 2
	NodeClassMethod        NodeClass = 4
	NodeClassObjectType    NodeClass = 8
	NodeClassVariableType  NodeClass = 16
	NodeClassReferenceType NodeClass = 32
	NodeClassDataType      NodeClass = 64
	NodeClassView          NodeClass = 128
)

// Attribute identifiers from the OPC Foundation AttributeIds table.
const (
	AttributeNodeID      uint32 = 1
	AttributeNodeClass   uint32 = 2
	AttributeBrowseName  uint32 = 3
	AttributeDisplayName uint32 = 4
	AttributeDescription uint32 = 5
	// EventNotifier is mandatory for every Object, which Table 11 of
	// OPC 10000-3 requires and its attribute matrix repeats.
	AttributeEventNotifier   uint32 = 12
	AttributeValue           uint32 = 13
	AttributeDataType        uint32 = 14
	AttributeValueRank       uint32 = 15
	AttributeArrayDimensions uint32 = 16
	AttributeAccessLevel     uint32 = 17
	AttributeUserAccessLevel uint32 = 18
	// MinimumSamplingInterval says how current a DataItem's value is.
	// A.3.1.3 assigns the DA Scan Rate property to it.
	AttributeMinimumSamplingInterval uint32 = 19
	AttributeHistorizing             uint32 = 20
)

// AccessLevel bits from OPC 10000-3 AccessLevelType.
const (
	AccessLevelCurrentRead  byte = 1 << 0
	AccessLevelCurrentWrite byte = 1 << 1
)

// ValueRank describes whether a value is scalar or an array. Part 8 uses
// OneOrMoreDimensions for DA arrays because their dimension count is unknown.
const (
	ValueRankAny                 int32 = -2
	ValueRankScalar              int32 = -1
	ValueRankOneOrMoreDimensions int32 = 0
)

// Standard node identifiers from the OPC Foundation NodeIds table.
const (
	NodeIDReferences           uint32 = 31
	NodeIDNonHierarchicalRefs  uint32 = 32
	NodeIDHierarchicalRefs     uint32 = 33
	NodeIDHasChild             uint32 = 34
	NodeIDOrganizes            uint32 = 35
	NodeIDAggregates           uint32 = 44
	NodeIDHasTypeDefinition    uint32 = 40
	NodeIDHasProperty          uint32 = 46
	NodeIDHasComponent         uint32 = 47
	NodeIDBaseObjectType       uint32 = 58
	NodeIDFolderType           uint32 = 61
	NodeIDBaseDataVariableType uint32 = 63
	NodeIDRootFolder           uint32 = 84
	NodeIDObjectsFolder        uint32 = 85
	NodeIDTypesFolder          uint32 = 86
	NodeIDViewsFolder          uint32 = 87
	NodeIDPropertyType         uint32 = 68
	NodeIDServerType           uint32 = 2004
	NodeIDServer               uint32 = 2253
	NodeIDServerArray          uint32 = 2254
	NodeIDNamespaceArray       uint32 = 2255
)

// ValueRankOneDimension is the ValueRank of the standard Server properties,
// which are arrays of a known single dimension. A DA source's own arrays get
// ValueRankOneOrMoreDimensions instead, because their dimension count is not
// known until one is read.
const ValueRankOneDimension int32 = 1

// Built-in DataType identifiers from the same table.
const (
	NodeIDBoolean      uint32 = 1
	NodeIDSByte        uint32 = 2
	NodeIDByte         uint32 = 3
	NodeIDInt16        uint32 = 4
	NodeIDUInt16       uint32 = 5
	NodeIDInt32        uint32 = 6
	NodeIDUInt32       uint32 = 7
	NodeIDInt64        uint32 = 8
	NodeIDUInt64       uint32 = 9
	NodeIDFloat        uint32 = 10
	NodeIDDouble       uint32 = 11
	NodeIDString       uint32 = 12
	NodeIDDateTime     uint32 = 13
	NodeIDBaseDataType uint32 = 24
	NodeIDDecimal      uint32 = 50
)

// dataTypeNodeIDs maps the UA DataType names this adapter produces onto their
// standard identifiers.
var dataTypeNodeIDs = map[DataType]uint32{
	DataTypeBoolean: NodeIDBoolean,
	DataTypeSByte:   NodeIDSByte,
	DataTypeByte:    NodeIDByte,
	DataTypeInt16:   NodeIDInt16,
	DataTypeUInt16:  NodeIDUInt16,
	DataTypeInt32:   NodeIDInt32,
	DataTypeUInt32:  NodeIDUInt32,
	DataTypeInt64:   NodeIDInt64,
	DataTypeUInt64:  NodeIDUInt64,
	DataTypeFloat:   NodeIDFloat,
	DataTypeDouble:  NodeIDDouble,
	DataTypeString:  NodeIDString,
	DataTypeDecimal: NodeIDDecimal,
	// A value with no type carries the abstract base type rather than a
	// concrete one it does not have.
	DataTypeNull: NodeIDBaseDataType,
}

// DataTypeNodeID resolves a UA DataType to its standard NodeId.
func DataTypeNodeID(dataType DataType) (NodeID, bool) {
	identifier, ok := dataTypeNodeIDs[dataType]
	if !ok {
		return NodeID{}, false
	}
	return NumericNodeID(0, identifier), true
}

// Reference is one reference from a node.
type Reference struct {
	ReferenceTypeID NodeID
	IsForward       bool
	TargetID        ExpandedNodeID
	BrowseName      QualifiedName
	DisplayName     LocalizedText
	NodeClass       NodeClass
	TypeDefinition  ExpandedNodeID
}

// Node is one node in the address space.
type Node struct {
	ID             NodeID
	Class          NodeClass
	BrowseName     QualifiedName
	DisplayName    LocalizedText
	TypeDefinition NodeID

	// DataType and the access level apply to variables only.
	DataType  NodeID
	ValueRank int32
	// AccessLevel is what the adapter reports. AccessRightsKnown records
	// whether the source actually told us: OPC DA carries access rights in
	// AddItems, not in Browse, so a browsed item usually arrives without them.
	AccessLevel         byte
	AccessRightsKnown   bool
	accessGeneration    uint64
	registrationVersion opcda.ItemRegistrationVersion
	// populationGeneration identifies the DA connection that supplied the
	// node's forward references and discovered item properties.
	populationGeneration uint64
	propertiesDiscovered bool
	// A discovery started before registration metadata was retired cannot attach its old inventory.
	propertyRevision uint64
	// Keep ownership until the next discovery, even when a parent refresh
	// clears the item's property references.
	propertyNodeIDs []NodeID
	// DataTypeKnown records whether the canonical DA type has a concrete UA
	// mapping. The source typically supplies the type in an AddItems result.
	DataTypeKnown bool
	// canonicalType retains the exact DA VARTYPE for strictly typed Writes.
	canonicalType  *opcda.DAVarType
	typeGeneration uint64

	// semanticProperties remembers what each semantic property last said, and
	// semanticGeneration counts how often one of them was seen to change.
	// Neither is ever served: a property is read from the source every time a
	// client asks. They exist so that OPC 10000-8 clause 5.2's SemanticsChanged
	// bit can be set on a notification, which requires noticing a change.
	semanticProperties map[string]string
	semanticGeneration uint64

	// MinimumSamplingInterval is how current the source keeps this item's
	// value, in milliseconds. A.3.1.3 assigns the DA Scan Rate property to it.
	// MinimumSamplingIntervalKnown records whether the source said: an item
	// whose Scan Rate nobody has read carries no interval rather than zero,
	// which OPC 10000-3 reads as "the server samples as fast as possible".
	MinimumSamplingInterval      float64
	MinimumSamplingIntervalKnown bool

	// OwnItemID records that this node is a DA item property that the source
	// also exposes as an item of its own, so ItemID names the property rather
	// than the item it describes. OPC 10000-8 A.3.1.4 makes such a property
	// writable, and this is what lets a Write reach it.
	OwnItemID bool

	// DescriptionOffered records that the source offers Item Description for
	// this item, which OPC 10000-8 Table A.1 maps to the Description attribute.
	// It stores whether the property exists, never its text: the description is
	// read from the source each time a client asks for it.
	DescriptionOffered bool

	// ItemID is the exact DA ItemID a variable stands for. It is empty for a
	// folder, because design §35.2 forbids inventing an ItemID for a branch.
	ItemID opcda.DAItemID
	// Direct resolution reserves a slot until the DA source confirms the item.
	unconfirmedDirectItem bool

	// LocalValue answers a variable the server reports about itself, such as
	// the standard NamespaceArray or ServerStatus. It is nil for every
	// variable that stands for a DA item, and the two are mutually exclusive:
	// a DA process value is never held in the address space, only passed
	// through from a source read. It is a function because some of these
	// values, CurrentTime above all, have to be answered as of the read.
	LocalValue func(now time.Time) Variant

	References []Reference
	branch     *browseBranch
	property   *itemPropertyTarget
}

// IsLocalVariable reports a variable the server answers from its own address
// space rather than from the DA source.
func (n *Node) IsLocalVariable() bool {
	return n != nil && n.Class == NodeClassVariable && n.LocalValue != nil
}

func (n *Node) hasCurrentProperties(generation uint64) bool {
	return n.propertiesDiscovered && n.populationGeneration == generation
}

// staticLocalValue holds a value that does not change between reads.
func staticLocalValue(value Variant) func(time.Time) Variant {
	return func(time.Time) Variant { return value }
}

// AddressSpaceConfig carries what the adapter cannot derive from the source.
// ServerLimits are the operating bounds OPC 10000-5 Table 10 has a server
// publish under ServerCapabilities. Part 4 7.9 sends a client here for the
// continuation point limit; the rest are the same kind of promise.
type ServerLimits struct {
	MinPublishingInterval       time.Duration
	MaxBrowseContinuationPoints int
	MaxNodesPerRead             int
	MaxNodesPerWrite            int
	MaxNodesPerBrowse           int
}

// DefaultSourceFolderName is the default browse label for the local DA source.
const DefaultSourceFolderName = "Source"

type AddressSpaceConfig struct {
	// NamespaceURI identifies this adapter's namespace and is kept stable
	// across restarts. Design §35.2 forbids treating a namespace index as
	// persistent identity, so the URI is the durable name.
	NamespaceURI string
	// SourceFolderName is the display label for the folder that holds the
	// source's address space. It is also the BrowseName when it fits.
	SourceFolderName string
	// ApplicationURI is this server's own URI, which the standard ServerArray
	// property reports. It is the endpoint's ApplicationUri; OPC 10000-5 8.3.2
	// has index 0 of the array name the local server.
	ApplicationURI string
	// The remaining fields describe the adapter itself and are reported by the
	// standard Server BuildInfo. None of them comes from the DA source.
	// Limits are the bounds this server publishes under ServerCapabilities.
	// They must be the bounds it actually enforces: a limit a client reads and
	// then finds untrue is worse than one it could not read at all.
	Limits           ServerLimits
	ProductURI       string
	ManufacturerName string
	ProductName      string
	SoftwareVersion  string
	BuildNumber      string
	BuildDate        time.Time
}

const standardNamespaceURI = "http://opcfoundation.org/UA/"

func (config AddressSpaceConfig) validate() error {
	if config.NamespaceURI == "" {
		return fmt.Errorf("a namespace URI is required and must be stable across restarts")
	}
	if config.ApplicationURI == "" {
		// 10000-5 8.3.2 puts it at index 1 of the namespace table and index 0
		// of the server table, so an absent one is a hole in both rather than
		// a missing label.
		return fmt.Errorf("an application URI is required: it is this server's identity " +
			"at index 1 of the namespace table")
	}
	if config.ApplicationURI == standardNamespaceURI {
		return fmt.Errorf("the OPC UA application URI matches the reserved standard namespace URI")
	}
	if config.NamespaceURI == standardNamespaceURI {
		return fmt.Errorf("the OPC UA source namespace URI matches the reserved standard namespace URI")
	}
	if config.NamespaceURI == config.ApplicationURI {
		return fmt.Errorf("the OPC UA source namespace URI must differ from the application URI")
	}
	if config.SourceFolderName == "" {
		return fmt.Errorf("a source folder name is required")
	}
	return nil
}

func (config AddressSpaceConfig) ValidateForConfiguration() error { return config.validate() }

const localServerNamespaceIndex uint16 = 1

// AdapterNamespaceIndex is the namespace for DA nodes. OPC 10000-5 §8.3.2
// reserves index 0 for OPC UA and index 1 for the local server.
const AdapterNamespaceIndex uint16 = 2

// A branch visible again after removal receives a new binding even if it has
// the same NodeID. Pending Browse results belong to the previous binding.
type browseBranch struct {
	id      NodeID
	path    []string
	pathKey string
	itemID  opcda.DAItemID
}

// AddressSpace holds the standard nodes plus the nodes discovered from the DA
// source. It is safe for concurrent readers because a Browse can arrive on any
// connection.
type AddressSpace struct {
	config AddressSpaceConfig

	mu    sync.RWMutex
	nodes map[string]*Node
	// branches indexes the bindings currently advertised by the source.
	branches map[string]*browseBranch
	// sourceFolder is the node DA branches and items hang from.
	sourceFolder NodeID
	// binaryLimits bounds the encoder used for the server's own structures.
	binaryLimits BinaryLimits
	// standardNodeCount is how many of the nodes are this server's own, fixed
	// from construction, so the budget can count only what the source added.
	standardNodeCount int
	// startTime is what the standard ServerStatus reports as StartTime.
	startTime time.Time
}

// nodeKey renders a NodeId as a map key. NodeID carries a byte slice, so it is
// not directly comparable.
func nodeKey(id NodeID) string { return id.String() }

func NewAddressSpace(config AddressSpaceConfig) (*AddressSpace, error) {
	if err := config.validate(); err != nil {
		return nil, err
	}
	sourceFolder := StringNodeID(AdapterNamespaceIndex, config.SourceFolderName)
	if !stringNodeIdentifierInBounds(config.SourceFolderName) ||
		strings.HasPrefix(config.SourceFolderName, branchNodePrefix) ||
		strings.HasPrefix(config.SourceFolderName, branchPathNodePrefix) ||
		strings.HasPrefix(config.SourceFolderName, itemNodePrefix) ||
		strings.HasPrefix(config.SourceFolderName, escapedItemNodePrefix) ||
		strings.HasPrefix(config.SourceFolderName, propertyNodePrefix) ||
		strings.HasPrefix(config.SourceFolderName, otherPropertyNodePrefix) {
		// DA nodes use string identifiers in this namespace. A numeric folder
		// identifier leaves those strings available to the source.
		sourceFolder = NumericNodeID(AdapterNamespaceIndex, 1)
	}
	space := &AddressSpace{
		config:       config,
		nodes:        make(map[string]*Node),
		branches:     make(map[string]*browseBranch),
		sourceFolder: sourceFolder,
		binaryLimits: DefaultBinaryLimits(),
		// The start time is when the address space was built, which is when
		// this server began answering.
		startTime: time.Now().UTC(),
	}
	space.addStandardNodes()
	return space, nil
}

// NamespaceURIs puts the standard and application URIs at the indices
// reserved by OPC 10000-5, then the stable namespace for DA nodes at index 2.
func (s *AddressSpace) NamespaceURIs() []string {
	return []string{
		standardNamespaceURI,
		s.config.ApplicationURI,
		s.config.NamespaceURI,
	}
}

func (s *AddressSpace) SourceFolderID() NodeID { return s.sourceFolder }

func folderNode(id NodeID, name string) *Node {
	return &Node{
		ID:             id,
		Class:          NodeClassObject,
		BrowseName:     QualifiedName{Namespace: 0, Name: name},
		DisplayName:    LocalizedText{Text: name},
		TypeDefinition: NumericNodeID(0, NodeIDFolderType),
	}
}

func (s *AddressSpace) addStandardNodes() {
	root := folderNode(NumericNodeID(0, NodeIDRootFolder), "Root")
	objects := folderNode(NumericNodeID(0, NodeIDObjectsFolder), "Objects")
	types := folderNode(NumericNodeID(0, NodeIDTypesFolder), "Types")
	// OPC 10000-5 8.2 gives Root three standard entry points, and a client
	// walking the address space expects all three. Types and Views are both
	// empty here -- no type node is materialised, which 10000-3 4.6 permits,
	// and 8.2.3 makes Views the entry point for View nodes this server has
	// none of. An empty folder says "nothing here"; a missing one says nothing
	// at all, and leaves a client to guess whether the server has no views or
	// simply did not build the tree.
	views := folderNode(NumericNodeID(0, NodeIDViewsFolder), "Views")
	sourceBrowseName := s.config.SourceFolderName
	if !qualifiedNameTextWithinBounds(sourceBrowseName) {
		sourceBrowseName = DefaultSourceFolderName
	}
	source := &Node{
		ID:             s.sourceFolder,
		Class:          NodeClassObject,
		BrowseName:     QualifiedName{Namespace: AdapterNamespaceIndex, Name: sourceBrowseName},
		DisplayName:    LocalizedText{Text: s.config.SourceFolderName},
		TypeDefinition: NumericNodeID(0, NodeIDFolderType),
		branch:         &browseBranch{id: s.sourceFolder},
	}
	s.branches[""] = source.branch

	// OPC 10000-5 8.3.2 places a Server object in every server's address
	// space. A UA client reads its NamespaceArray before it does anything
	// else, because a namespace index means nothing on its own: only the URI
	// it stands for is stable, which is the same reason design §35.2 keeps the
	// URI rather than the index as this adapter's durable name. Without these
	// nodes a conforming client cannot get past connecting.
	server := &Node{
		ID:             NumericNodeID(0, NodeIDServer),
		Class:          NodeClassObject,
		BrowseName:     QualifiedName{Namespace: 0, Name: "Server"},
		DisplayName:    LocalizedText{Text: "Server"},
		TypeDefinition: NumericNodeID(0, NodeIDServerType),
	}
	// The ServerArray names the servers this endpoint knows about. This
	// adapter aggregates nothing, so it holds exactly one entry: itself.
	serverArray := standardProperty(NodeIDServerArray, "ServerArray", []string{s.config.ApplicationURI})
	namespaceArray := standardProperty(NodeIDNamespaceArray, "NamespaceArray", s.NamespaceURIs())

	organizes := NumericNodeID(0, NodeIDOrganizes)
	hasProperty := NumericNodeID(0, NodeIDHasProperty)
	addForward(root, organizes, objects)
	addForward(root, organizes, types)
	addForward(root, organizes, views)
	addForward(objects, organizes, source)
	addForward(objects, organizes, server)
	addForward(server, hasProperty, serverArray)
	addForward(server, hasProperty, namespaceArray)
	// The inverse reference lets a client walk back up the hierarchy.
	addInverse(objects, organizes, root)
	addInverse(types, organizes, root)
	addInverse(views, organizes, root)
	addInverse(source, organizes, objects)
	addInverse(server, organizes, objects)
	addInverse(serverArray, hasProperty, server)
	addInverse(namespaceArray, hasProperty, server)

	standard := []*Node{root, objects, types, views, source, server, serverArray, namespaceArray}
	standard = append(standard, s.addServerStatusNodes(server)...)
	standard = append(standard, s.addServerCapabilitiesNodes(server)...)
	standard = append(standard, s.addServerRedundancyNodes(server)...)
	for _, node := range standard {
		s.nodes[nodeKey(node.ID)] = node
	}
	s.standardNodeCount = len(s.nodes)
}

// standardProperty builds one of the Server object's String array properties.
func standardProperty(identifier uint32, name string, values []string) *Node {
	value := Variant{Type: BuiltInString, IsArray: true, Value: values}
	return &Node{
		ID:             NumericNodeID(0, identifier),
		Class:          NodeClassVariable,
		BrowseName:     QualifiedName{Namespace: 0, Name: name},
		DisplayName:    LocalizedText{Text: name},
		TypeDefinition: NumericNodeID(0, NodeIDPropertyType),
		DataType:       NumericNodeID(0, NodeIDString),
		DataTypeKnown:  true,
		ValueRank:      ValueRankOneDimension,
		// The server knows its own properties exactly, so unlike a DA item
		// these carry a genuine access level rather than an assumed one.
		AccessLevel:       AccessLevelCurrentRead,
		AccessRightsKnown: true,
		LocalValue:        staticLocalValue(value),
	}
}

func referenceTo(referenceType NodeID, target *Node, forward bool) Reference {
	return Reference{
		ReferenceTypeID: referenceType,
		IsForward:       forward,
		TargetID:        ExpandedNodeID{NodeID: target.ID},
		BrowseName:      target.BrowseName,
		DisplayName:     target.DisplayName,
		NodeClass:       target.Class,
		TypeDefinition:  ExpandedNodeID{NodeID: target.TypeDefinition},
	}
}

// typeDefinitionNodes names the standard type definition nodes this address
// space points its instances at. OPC 10000-3 4.6 lets a server "use well-known
// NodeIds without representing the corresponding TypeDefinitionNodes in their
// AddressSpace", which is what this does -- the nodes themselves are not
// materialised, so their names and classes are carried here instead. Both come
// from the OPC Foundation's NodeIds.csv and scripts/spec-check/check.py
// compares them with it.
var typeDefinitionNodes = map[uint32]struct {
	Name  string
	Class NodeClass
}{
	NodeIDBaseObjectType:         {"BaseObjectType", NodeClassObjectType},
	NodeIDFolderType:             {"FolderType", NodeClassObjectType},
	NodeIDServerType:             {"ServerType", NodeClassObjectType},
	NodeIDBaseDataVariableType:   {"BaseDataVariableType", NodeClassVariableType},
	NodeIDPropertyType:           {"PropertyType", NodeClassVariableType},
	NodeIDDataItemType:           {"DataItemType", NodeClassVariableType},
	NodeIDAnalogItemType:         {"AnalogItemType", NodeClassVariableType},
	NodeIDTwoStateDiscreteType:   {"TwoStateDiscreteType", NodeClassVariableType},
	NodeIDMultiStateDiscreteType: {"MultiStateDiscreteType", NodeClassVariableType},
}

// TypeDefinitionReference는 노드에서 출발하는 HasTypeDefinition 참조를 반환한다.
// OPC 10000-3 5.6.2와 5.5.1은 각 Variable과 Object에 정확히 하나의
// 타입 정의와 그 정의로 향하는 HasTypeDefinition 참조를 요구한다.
//
// It is built here rather than stored on the node because a node's type
// definition can change after the node exists: A.3.1.3 promotes an item from
// DataItemType once its properties say it is an AnalogItemType, and a stored
// reference would still name the type the item had when it was created.
func (node *Node) TypeDefinitionReference() (Reference, bool) {
	if node.Class != NodeClassObject && node.Class != NodeClassVariable {
		return Reference{}, false
	}
	if node.TypeDefinition.IsNull() {
		return Reference{}, false
	}
	target, known := typeDefinitionNodes[node.TypeDefinition.Numeric]
	if !known || node.TypeDefinition.Namespace != 0 {
		return Reference{}, false
	}
	return Reference{
		ReferenceTypeID: NumericNodeID(0, NodeIDHasTypeDefinition),
		IsForward:       true,
		TargetID:        ExpandedNodeID{NodeID: node.TypeDefinition},
		BrowseName:      QualifiedName{Namespace: 0, Name: target.Name},
		DisplayName:     LocalizedText{Text: target.Name},
		NodeClass:       target.Class,
		// Table 168 gives a type definition only to an Object or a Variable,
		// and a TypeDefinitionNode is neither.
	}, true
}

func addForward(from *Node, referenceType NodeID, to *Node) {
	from.References = append(from.References, referenceTo(referenceType, to, true))
}

func addInverse(from *Node, referenceType NodeID, to *Node) {
	from.References = append(from.References, referenceTo(referenceType, to, false))
}

// Node resolves a node identifier.
func (s *AddressSpace) Node(id NodeID) (*Node, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if node, ok := s.nodes[nodeKey(id)]; ok {
		return node, true
	}
	if strings.HasPrefix(id.StringID, itemNodePrefix) {
		if itemID, ok := ItemIDForNode(id); ok {
			node, exists := s.nodes[nodeKey(publishedItemNodeID(itemID))]
			return node, exists
		}
	}
	if canonical, ok := legacyPropertyAlias(id); ok {
		node, exists := s.nodes[nodeKey(canonical)]
		return node, exists
	}
	// Accept the old branch identifier for the same reported path and
	// ItemID. Resolving an alias does not populate a branch.
	path, itemID := legacyBranchIdentifierParts(id)
	if len(path) == 0 {
		return nil, false
	}
	branch := s.branches[branchPathKey(path)]
	if branch == nil || branch.itemID != itemID {
		return nil, false
	}
	node, ok := s.nodes[nodeKey(branch.id)]
	return node, ok
}

// VariableItemID resolves a NodeId to the exact DA ItemID it stands for.
func (s *AddressSpace) VariableItemID(id NodeID) (opcda.DAItemID, bool) {
	node, ok := s.Node(id)
	if !ok || node.Class != NodeClassVariable || node.ItemID == "" {
		return "", false
	}
	return node.ItemID, true
}

// ResolveVariable returns the node for a variable, creating an unbrowsed one
// when the identifier names a DA item the address space has not seen.
//
// The created node knows neither its canonical type nor its access rights,
// which is the same state a browsed item starts in, so the source decides both.
// It is not linked into the hierarchy: it was never browsed, so Browse must not
// report it as a child of anything.
func (s *AddressSpace) ResolveVariable(id NodeID, maxNodes int) (*Node, bool) {
	if node, ok := s.Node(id); ok {
		if node.Class != NodeClassVariable || node.ItemID == "" {
			return nil, false
		}
		return node, true
	}
	itemID, ok := ItemIDForNode(id)
	if !ok {
		return nil, false
	}
	id = publishedItemNodeID(itemID)

	s.mu.Lock()
	defer s.mu.Unlock()
	// Re-check under the write lock; another caller may have added it.
	if node, exists := s.nodes[nodeKey(id)]; exists {
		if node.Class != NodeClassVariable || node.ItemID == "" {
			return nil, false
		}
		return node, true
	}
	// Addressing items directly must not let a client grow the space without
	// limit, so the same node budget applies. A non-positive budget creates
	// nothing: there is no unlimited, and a caller that passes one by mistake
	// is refused rather than quietly allowed to grow the space without bound.
	if len(s.nodes)-s.standardNodeCount >= max(maxNodes, 0) {
		return nil, false
	}
	node := &Node{
		ID:          id,
		Class:       NodeClassVariable,
		BrowseName:  directItemBrowseName(itemID),
		DisplayName: LocalizedText{Text: string(itemID)},
		// DataItemType is the floor Annex A.3.1.3 sets. An item whose properties
		// nobody has asked for yet is not known to be analog or discrete, but it
		// is known to be a DA item, and BaseDataVariableType is a type Annex A
		// does not offer.
		TypeDefinition:        NumericNodeID(0, NodeIDDataItemType),
		ValueRank:             ValueRankAny,
		ItemID:                itemID,
		DataType:              NumericNodeID(0, NodeIDBaseDataType),
		unconfirmedDirectItem: true,
	}
	node.AccessLevel, node.AccessRightsKnown = accessLevelFor(nil)
	s.nodes[nodeKey(node.ID)] = node
	return node, true
}

// PopulateBranch adds the entries of one DA Browse result under the node the
// path names. It replaces whatever that node previously referenced, so a
// re-browse reflects the source rather than accumulating stale nodes.
func (s *AddressSpace) PopulateBranch(path []string, entries []opcda.BrowseEntry) error {
	_, _, err := s.populateBranch(path, nil, entries, math.MaxInt, 0)
	return err
}

func (s *AddressSpace) branchNode(path []string) *Node {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.branchNodeLocked(path)
}

func (s *AddressSpace) branchNodeLocked(path []string) *Node {
	if branch := s.branches[branchPathKey(path)]; branch != nil {
		return s.nodes[nodeKey(branch.id)]
	}
	return nil
}

func (s *AddressSpace) populateBranch(path []string, expected *browseBranch, entries []opcda.BrowseEntry, maxNodes int, connectionGeneration uint64) (*Node, []*Node, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	previous := s.branchNodeLocked(path)
	if previous == nil || (expected != nil && previous.branch != expected) {
		return nil, nil, uacpError(StatusBadNodeIdUnknown, "browse path %v has no matching node", path)
	}
	if previous.populationGeneration > connectionGeneration {
		return nil, nil, uacpError(StatusBadNotConnected, "the DA connection changed during Browse")
	}

	// Validate and count the complete update before retiring a branch or
	// publishing any new links. The node budget applies to the resulting space.
	ids := make([]NodeID, len(entries))
	forwardPositions := make(map[string]int, len(entries))
	additions := 0
	for index, entry := range entries {
		id, err := browseEntryID(path, entry)
		if err != nil {
			return nil, nil, uacpError(StatusBadInternalError, "%s", err.Error())
		}
		ids[index] = id
		key := nodeKey(id)
		if _, duplicate := forwardPositions[key]; !duplicate {
			forwardPositions[key] = len(forwardPositions)
			if s.nodes[key] == nil {
				additions++
			}
		}
	}
	retired := s.retiredBranches(previous, forwardPositions)
	remaining := maxNodes - (len(s.nodes) - s.standardNodeCount)
	if growth := additions - len(retired); growth > 0 && growth > remaining {
		return nil, nil, uacpError(StatusBadTooManyOperations, "the address space would exceed its %d node limit", maxNodes)
	}
	for _, branch := range retired {
		delete(s.branches, branch.branch.pathKey)
		delete(s.nodes, nodeKey(branch.ID))
		s.detachItemLinks(branch, nil)
	}
	s.detachItemLinks(previous, forwardPositions)

	// Publish a new snapshot so a concurrent Browse can finish reading the
	// previous references. The source supplies this branch's forward links.
	parent := *previous
	parent.populationGeneration = connectionGeneration
	parent.References = make([]Reference, 0, len(previous.References))
	for _, reference := range previous.References {
		if !reference.IsForward {
			parent.References = append(parent.References, reference)
		}
	}

	// OPC 10000-3 §4.4.4 identifies a reference by its source, type,
	// and target. Use one slot per target, ordered by first occurrence.
	forwardStart := len(parent.References)
	parent.References = slices.Grow(parent.References, len(forwardPositions))[:forwardStart+len(forwardPositions)]
	for index, entry := range entries {
		id := ids[index]
		key := nodeKey(id)
		child := nodeForEntry(id, parent.ID, entry, s.nodes[key], connectionGeneration)
		s.nodes[key] = child
		if entry.Kind == opcda.BrowseEntryBranch {
			childPath := append(append([]string(nil), path...), entry.Name)
			pathKey := branchPathKey(childPath)
			if child.branch == nil {
				child.branch = &browseBranch{id: id, path: childPath, pathKey: pathKey}
				if entry.ItemID != nil {
					child.branch.itemID = *entry.ItemID
				}
			}
			s.branches[pathKey] = child.branch
		}
		// Annex A.3.1.2: a folder standing for a DA branch references child
		// branches with Organizes and DA leaves with HasComponent. The
		// distinction is visible to any client that filters a Browse by
		// reference type, which is what a Part 8-aware client does -- one
		// asking for HasComponent used to find no items at all.
		reference := NumericNodeID(0, NodeIDOrganizes)
		if entry.Kind == opcda.BrowseEntryItem {
			reference = NumericNodeID(0, NodeIDHasComponent)
		}
		// Repeated entries can contribute metadata to the same item.
		// Keep its single reference in sync with the resulting node.
		parent.References[forwardStart+forwardPositions[key]] = referenceTo(reference, child, true)
		addInverse(child, reference, &parent)
	}
	s.nodes[nodeKey(parent.ID)] = &parent
	return &parent, retired, nil
}

func (s *AddressSpace) retiredBranches(parent *Node, returned map[string]int) []*Node {
	branches := []*Node{parent}
	seen := make(map[*browseBranch]struct{})
	for index := 0; index < len(branches); index++ {
		for _, reference := range branches[index].References {
			if !reference.IsForward || reference.NodeClass != NodeClassObject {
				continue
			}
			key := nodeKey(reference.TargetID.NodeID)
			if _, retained := returned[key]; index == 0 && retained {
				continue
			}
			child := s.nodes[key]
			if child == nil || child.branch == nil || s.branches[child.branch.pathKey] != child.branch {
				continue
			}
			if _, visited := seen[child.branch]; !visited {
				seen[child.branch] = struct{}{}
				branches = append(branches, child)
			}
		}
	}
	return branches[1:]
}

func (s *AddressSpace) detachItemLinks(parent *Node, returned map[string]int) {
	for _, reference := range parent.References {
		if !reference.IsForward || reference.NodeClass != NodeClassVariable {
			continue
		}
		key := nodeKey(reference.TargetID.NodeID)
		if _, retained := returned[key]; retained {
			continue
		}
		item := s.nodes[key]
		if item == nil {
			continue
		}
		updated := *item
		updated.References = slices.DeleteFunc(slices.Clone(item.References), func(link Reference) bool {
			return !link.IsForward && link.TargetID.NodeID.Equal(parent.ID)
		})
		s.nodes[key] = &updated
	}
}

func browseEntryID(path []string, entry opcda.BrowseEntry) (NodeID, error) {
	if entry.Name == "" {
		return NodeID{}, fmt.Errorf("a browse entry carried no name")
	}
	switch entry.Kind {
	case opcda.BrowseEntryBranch:
		childPath := append(append([]string(nil), path...), entry.Name)
		return BranchNodeID(childPath, entry.ItemID), nil
	case opcda.BrowseEntryItem:
		if entry.ItemID == nil {
			return NodeID{}, fmt.Errorf("a browse item carried no ItemID")
		}
		return publishedItemNodeID(*entry.ItemID), nil
	default:
		return NodeID{}, fmt.Errorf("browse entry kind %q is not known", entry.Kind)
	}
}

func nodeForEntry(id, parentID NodeID, entry opcda.BrowseEntry, previous *Node, connectionGeneration uint64) *Node {
	canonicalType := entry.CanonicalType
	typeGeneration := connectionGeneration
	keepRegistration := previous != nil && previous.registrationVersion.Sequence != 0 &&
		previous.registrationVersion.ConnectionGeneration >= connectionGeneration
	if previous != nil && (canonicalType == nil || keepRegistration || previous.typeGeneration > connectionGeneration) {
		// A fresh Browse normally omits the type that AddItems supplied.
		canonicalType = previous.canonicalType
		typeGeneration = previous.typeGeneration
	}
	node := &Node{
		ID:                   id,
		populationGeneration: connectionGeneration,
	}
	if previous != nil {
		// A branch keeps its links until its own refresh. The discovery cache
		// requires a fresh browse after a connection change. For an item's
		// properties, retain the facts confirmed for its current type and connection.
		keepForward := entry.Kind == opcda.BrowseEntryBranch ||
			(previous.populationGeneration == connectionGeneration && sameCanonicalType(previous.canonicalType, canonicalType))
		if keepForward {
			*node = *previous
			node.References = nil
		}
		node.registrationVersion = previous.registrationVersion
		node.propertyRevision = previous.propertyRevision
		node.propertyNodeIDs = previous.propertyNodeIDs
		for _, reference := range previous.References {
			if (reference.IsForward && keepForward) ||
				(!reference.IsForward && entry.Kind == opcda.BrowseEntryItem && !reference.TargetID.NodeID.Equal(parentID)) {
				node.References = append(node.References, reference)
			}
		}
	}
	node.BrowseName = browseNameFromDA(entry.Name)
	node.DisplayName = LocalizedText{Text: entry.Name}
	if entry.Kind == opcda.BrowseEntryBranch {
		node.populationGeneration = max(node.populationGeneration, connectionGeneration)
		node.Class = NodeClassObject
		node.TypeDefinition = NumericNodeID(0, NodeIDFolderType)
		return node
	}

	node.Class = NodeClassVariable
	node.ItemID = *entry.ItemID
	node.unconfirmedDirectItem = false
	if node.TypeDefinition.IsNull() {
		// Annex A.3.1.3 describes the default until properties are known.
		node.TypeDefinition = NumericNodeID(0, NodeIDDataItemType)
		node.ValueRank = ValueRankAny
		node.DataType = NumericNodeID(0, NodeIDBaseDataType)
	}
	if canonicalType != nil {
		applyDAVariableType(node, *canonicalType)
		node.typeGeneration = typeGeneration
	}
	node.AccessLevel, node.AccessRightsKnown = accessLevelFor(entry.AccessRights)
	node.accessGeneration = connectionGeneration
	if previous != nil && (keepRegistration || (previous.AccessRightsKnown &&
		(entry.AccessRights == nil || previous.accessGeneration > connectionGeneration))) {
		node.AccessLevel = previous.AccessLevel
		node.AccessRightsKnown = previous.AccessRightsKnown
		node.accessGeneration = previous.accessGeneration
	}
	return node
}

// accessLevelFor maps DA access rights onto the UA access level and reports
// whether the source supplied them.
//
// OPC DA carries access rights in the AddItems result, not in Browse, so a
// browsed item normally arrives without them. When they are unknown the adapter
// reports the node as readable and writable, because the adapter itself imposes
// no restriction: the source is the authority and answers OPC_E_BADRIGHTS for
// an operation it does not permit, which Part 8 Table A.4 and A.5 map to
// Bad_NotReadable and Bad_NotWritable. Reporting no access instead would be the
// adapter claiming a restriction it does not enforce and cannot verify.
func accessLevelFor(rights *opcda.DAAccessRights) (byte, bool) {
	if rights == nil {
		return AccessLevelCurrentRead | AccessLevelCurrentWrite, false
	}
	var level byte
	if rights.Read {
		level |= AccessLevelCurrentRead
	}
	if rights.Write {
		level |= AccessLevelCurrentWrite
	}
	return level, true
}

// accessLevelAtGeneration uses DA item rights only for the connection that
// reported them. Standard nodes and property nodes have their own access level.
func (node *Node) accessLevelAtGeneration(connectionGeneration uint64) (byte, bool) {
	if node.accessGeneration != connectionGeneration && node.Class == NodeClassVariable &&
		node.ItemID != "" && !node.IsItemPropertyNode() {
		return accessLevelFor(nil)
	}
	return node.AccessLevel, node.AccessRightsKnown
}

// typeAtGeneration returns the canonical DA type and its UA representation.
// The type of an ordinary DA item applies only to the connection that reported it.
func (node *Node) typeAtGeneration(connectionGeneration uint64) (*opcda.DAVarType, NodeID, int32) {
	if node.canonicalType != nil && node.typeGeneration != connectionGeneration &&
		node.ItemID != "" && !node.IsItemPropertyNode() {
		return nil, NumericNodeID(0, NodeIDBaseDataType), ValueRankAny
	}
	return node.canonicalType, node.DataType, node.ValueRank
}

func (node *Node) deniesAccess(access byte, connectionGeneration uint64) bool {
	level, known := node.accessLevelAtGeneration(connectionGeneration)
	return known && level&access == 0
}

// LearnFromRead records what a Read result taught about a variable.
//
// OPC DA reports an item's canonical type and access rights in the AddItems
// result, which a Browse never produces, so a browsed node starts out knowing
// neither. A Read goes through AddItems, so its result is the source telling us
// — and recording it makes the node's attributes accurate for every client that
// comes after, rather than leaving them permanently unknown.
func (s *AddressSpace) LearnFromRead(id NodeID, result opcda.ReadResult, connectionGeneration uint64) {
	if result.CanonicalType == nil && result.AccessRights == nil {
		return
	}
	if result.HRESULTPresent && sourceRejectedItem(result.HRESULT) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.learnItemMetadata(s.nodes[nodeKey(id)], result.CanonicalType, result.AccessRights, connectionGeneration, result.RegistrationVersion)
}

func (s *AddressSpace) observeValueReads(nodes []*Node, results []opcda.ReadResult, connectionGeneration uint64, maxNodes int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for index, observed := range nodes {
		result := results[index]
		rejected := result.HRESULTPresent && sourceRejectedItem(result.HRESULT)
		wrongItem := observed.unconfirmedDirectItem && result.ItemID != observed.ItemID
		confirmed := result.CanonicalType != nil || result.AccessRights != nil || result.Value != nil || result.UndecodedSample != nil
		if rejected || wrongItem || !confirmed {
			if result.ItemID == observed.ItemID && result.HRESULTPresent && result.HRESULT == OPCEInvalidHandle {
				s.retireItemRegistrationLocked(observed.ID, result.RegistrationVersion)
			}
			s.releaseUnconfirmedItem(observed)
			continue
		}
		s.learnItemMetadata(s.nodeForObservation(observed, maxNodes), result.CanonicalType, result.AccessRights, connectionGeneration, result.RegistrationVersion)
	}
}

func sourceRejectedItem(hr opcda.HRESULT) bool {
	return hr == OPCEUnknownItemID || hr == OPCEInvalidItemID || hr == OPCEInvalidHandle
}

func (s *AddressSpace) observeItemRegistration(observed *Node, canonicalType *opcda.DAVarType, rights *opcda.DAAccessRights, connectionGeneration uint64, version opcda.ItemRegistrationVersion, maxNodes int) {
	if observed == nil || (!observed.unconfirmedDirectItem && version.Sequence == 0) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.learnItemMetadata(s.nodeForObservation(observed, maxNodes), canonicalType, rights, connectionGeneration, version)
}

func (s *AddressSpace) retireItemRegistration(id NodeID, version opcda.ItemRegistrationVersion) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.retireItemRegistrationLocked(id, version)
}

func (s *AddressSpace) retireItemRegistrationLocked(id NodeID, version opcda.ItemRegistrationVersion) {
	if version.Sequence == 0 {
		return
	}
	key := nodeKey(id)
	node := s.nodes[key]
	if node == nil || node.Class != NodeClassVariable || node.unconfirmedDirectItem {
		return
	}
	current := node.registrationVersion
	if version.ConnectionGeneration < max(node.populationGeneration, node.accessGeneration, node.typeGeneration, current.ConnectionGeneration) ||
		(version.ConnectionGeneration == current.ConnectionGeneration && version.Sequence < current.Sequence) {
		return
	}
	retired := *node
	// Keep the retired version so an earlier result cannot restore its metadata.
	retired.registrationVersion = version
	retired.canonicalType = nil
	retired.typeGeneration = version.ConnectionGeneration
	retired.DataType = NumericNodeID(0, NodeIDBaseDataType)
	retired.DataTypeKnown = false
	retired.ValueRank = ValueRankAny
	retired.AccessLevel, retired.AccessRightsKnown = accessLevelFor(nil)
	retired.accessGeneration = version.ConnectionGeneration
	s.clearItemProperties(&retired)
	s.nodes[key] = &retired
}

// nodeForObservation runs under the write lock and accounts for a reservation
// an overlapping operation released while the source call was pending.
func (s *AddressSpace) nodeForObservation(observed *Node, maxNodes int) *Node {
	current := s.nodes[nodeKey(observed.ID)]
	if current == nil && observed.unconfirmedDirectItem && len(s.nodes)-s.standardNodeCount < maxNodes {
		return observed
	}
	return current
}

// releaseUnconfirmedItems releases only the snapshots the caller resolved.
// Source confirmation replaces the snapshot under the same write lock.
func (s *AddressSpace) releaseUnconfirmedItems(nodes []*Node) {
	if len(nodes) == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, observed := range nodes {
		s.releaseUnconfirmedItem(observed)
	}
}

// releaseUnconfirmedItem runs under the address-space write lock.
func (s *AddressSpace) releaseUnconfirmedItem(observed *Node) {
	if observed == nil || !observed.unconfirmedDirectItem {
		return
	}
	key := nodeKey(observed.ID)
	if s.nodes[key] == observed {
		delete(s.nodes, key)
	}
}

// learnItemMetadata runs under the address-space write lock.
func (s *AddressSpace) learnItemMetadata(node *Node, canonicalType *opcda.DAVarType, rights *opcda.DAAccessRights, connectionGeneration uint64, version opcda.ItemRegistrationVersion) {
	if node == nil || node.Class != NodeClassVariable {
		return
	}
	if version.Sequence != 0 {
		connectionGeneration = version.ConnectionGeneration
	}
	current := node.registrationVersion
	if connectionGeneration < max(node.populationGeneration, node.accessGeneration, node.typeGeneration, current.ConnectionGeneration) ||
		(connectionGeneration == current.ConnectionGeneration && current.Sequence != 0 && version.Sequence <= current.Sequence) {
		// A callback or Read can arrive after a newer AddItems result.
		return
	}
	typeChanged := canonicalType != nil && node.canonicalType != nil && *node.canonicalType != *canonicalType
	learnType := canonicalType != nil && (node.canonicalType == nil || typeChanged || connectionGeneration != node.typeGeneration)
	learnRights := rights != nil && (version.Sequence != 0 || !node.AccessRightsKnown || connectionGeneration > node.accessGeneration)
	if !learnType && !learnRights && !node.unconfirmedDirectItem && version.Sequence == 0 {
		return
	}

	// Readers can hold the previous node while its metadata is learned.
	enriched := *node
	enriched.unconfirmedDirectItem = false
	if version.Sequence != 0 {
		enriched.registrationVersion = version
	}
	if learnType {
		if typeChanged {
			s.clearItemProperties(&enriched)
		}
		applyDAVariableType(&enriched, *canonicalType)
		enriched.typeGeneration = connectionGeneration
	}
	if learnRights {
		enriched.AccessLevel, enriched.AccessRightsKnown = accessLevelFor(rights)
		enriched.accessGeneration = connectionGeneration
	}
	s.nodes[nodeKey(node.ID)] = &enriched
}

// NodeCount reports how many nodes the space holds, for diagnostics.
func (s *AddressSpace) NodeCount() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.nodes)
}

// SourceNodeCount reports how many nodes came from the DA source. The node
// budget counts these and not the server's own standard nodes: the budget
// exists to stop a source with a very large or hostile address space from
// exhausting memory, and the standard nodes are a fixed set this server always
// publishes. Counting them would mean that adding a node the specification
// requires silently reduced how many DA items an operator's configured limit
// allows.
func (s *AddressSpace) SourceNodeCount() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.nodes) - s.standardNodeCount
}
