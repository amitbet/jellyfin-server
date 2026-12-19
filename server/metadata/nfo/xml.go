// Minimal, forgiving XML DOM for NFO files (System.Xml XmlReader with
// CheckCharacters=false, comments and processing instructions ignored).
package nfo

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"strings"
)

// Node is one XML element.
type Node struct {
	Name     string
	Attrs    map[string]string
	Children []*Node
	text     strings.Builder
	// Inner is the raw inner XML (ReadInnerXml).
	Inner string
	// TextFirst is the text before the first child element (depth-1 text).
	TextFirst string
}

// Text is ReadElementContentAsString (concatenated character data).
func (n *Node) Text() string { return n.text.String() }

// Attr returns an attribute (GetAttribute) or "".
func (n *Node) Attr(name string) string { return n.Attrs[name] }

// Child returns the first child with the name.
func (n *Node) Child(name string) *Node {
	for _, c := range n.Children {
		if c.Name == name {
			return c
		}
	}
	return nil
}

// ParseXML parses a document and returns the root element.
func ParseXML(data []byte) (*Node, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = false
	dec.AutoClose = xml.HTMLAutoClose
	dec.Entity = xml.HTMLEntity
	dec.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }
	var stack []*Node
	var root *Node
	var starts []int64
	for {
		off := dec.InputOffset()
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			if root != nil {
				return root, nil
			}
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			n := &Node{Name: t.Name.Local, Attrs: map[string]string{}}
			if t.Name.Space != "" && !strings.Contains(t.Name.Space, "/") {
				n.Name = t.Name.Space + ":" + t.Name.Local
			}
			for _, a := range t.Attr {
				n.Attrs[a.Name.Local] = a.Value
			}
			if len(stack) > 0 {
				p := stack[len(stack)-1]
				if len(p.Children) == 0 {
					p.TextFirst = p.text.String()
				}
				p.Children = append(p.Children, n)
			} else if root == nil {
				root = n
			}
			stack = append(stack, n)
			starts = append(starts, dec.InputOffset())
			_ = off
		case xml.EndElement:
			if len(stack) == 0 {
				continue
			}
			n := stack[len(stack)-1]
			start := starts[len(starts)-1]
			if end := off; end >= start && int(end) <= len(data) {
				n.Inner = string(data[start:end])
			}
			if len(n.Children) == 0 {
				n.TextFirst = n.text.String()
			}
			stack = stack[:len(stack)-1]
			starts = starts[:len(starts)-1]
		case xml.CharData:
			if len(stack) > 0 {
				// Text is accumulated on every open ancestor, like
				// ReadElementContentAsString on mixed content.
				for _, s := range stack {
					s.text.Write(t)
				}
			}
		}
	}
	if root == nil {
		return nil, errors.New("nfo: no root element")
	}
	return root, nil
}
