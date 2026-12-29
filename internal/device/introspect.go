package device

import "encoding/xml"

// introspectChildren returns the names of the direct children in a D-Bus
// introspection document.
func introspectChildren(doc string) []string {
	var node struct {
		Children []struct {
			Name string `xml:"name,attr"`
		} `xml:"node"`
	}
	if xml.Unmarshal([]byte(doc), &node) != nil {
		return nil
	}
	var names []string
	for _, child := range node.Children {
		if child.Name != "" {
			names = append(names, child.Name)
		}
	}
	return names
}
