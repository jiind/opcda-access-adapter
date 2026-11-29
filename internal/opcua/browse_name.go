package opcua

import (
	"crypto/sha256"
	"fmt"
	"net/url"
)

func browseNameFromDA(name string) QualifiedName {
	if qualifiedNameTextWithinBounds(name) {
		return QualifiedName{Namespace: AdapterNamespaceIndex, Name: name}
	}
	// The local server qualifies its encoded names separately from the DA
	// names that happen to have the same text.
	return QualifiedName{
		Namespace: localServerNamespaceIndex,
		Name:      boundedEscapedText(name, "", maxQualifiedNameCharacters),
	}
}

func boundedEscapedText(text, prefix string, maxCharacters int) string {
	escaped := prefix + url.PathEscape(text)
	if len(escaped) <= maxCharacters {
		return escaped
	}
	return fmt.Sprintf("%s#%x", prefix, sha256.Sum256([]byte(text)))
}
