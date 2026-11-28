package fixture

// OptionalInterfaceProfile selects the interfaces offered by the staged DA server.
type OptionalInterfaceProfile string

const (
	NoBrowseProperties OptionalInterfaceProfile = "no-browse-properties"
	NoCallbacks        OptionalInterfaceProfile = "no-callbacks"
)

func (p OptionalInterfaceProfile) Valid() bool {
	return p == NoBrowseProperties || p == NoCallbacks
}
