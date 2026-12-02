package doc

import (
	"bytes"
	"fmt"
	"regexp"
	"strconv"

	"go.yaml.in/yaml/v4"
)

// splitFrontmatter detects the frontmatter block of src.
//
// It returns the raw YAML between the `---` markers, the 1-based line of the
// opening marker (0 when there is no frontmatter), whether a closing marker
// was found, the 1-based first line after the frontmatter, and a copy of the
// source in which the YAML content is blanked out with spaces. The masked
// copy has identical byte offsets, so Markdown parsing over it yields source
// positions that are valid for the original.
func splitFrontmatter(src []byte) (yamlSrc []byte, openLine int, closed bool, bodyLine int, masked []byte) {
	first, rest, hasNL := bytes.Cut(src, []byte("\n"))
	if string(bytes.TrimRight(first, " \t\r")) != "---" {
		return nil, 0, false, 1, src
	}
	openLine = 1
	masked = append([]byte(nil), src...)

	if !hasNL {
		// The file is exactly "---" with no trailing newline.
		return nil, openLine, false, 1, masked
	}

	offset := len(first) + 1 // start of line 2
	pos := 0
	for {
		eol := bytes.IndexByte(rest[pos:], '\n')
		var line []byte
		if eol < 0 {
			line = rest[pos:]
		} else {
			line = rest[pos : pos+eol]
		}
		if string(bytes.TrimRight(line, " \t\r")) == "---" {
			closeStart := offset + pos
			yamlSrc = src[offset:closeStart]
			for i := offset; i < closeStart; i++ {
				if masked[i] != '\n' && masked[i] != '\r' {
					masked[i] = ' '
				}
			}
			closing := 1 + bytes.Count(src[:closeStart], []byte{'\n'})
			return yamlSrc, openLine, true, closing + 1, masked
		}
		if eol < 0 {
			break
		}
		pos += eol + 1
	}
	return nil, openLine, false, 1, masked
}

// parseFrontmatter reads the frontmatter YAML into d. Only `title` means
// anything; every other key is ignored, because frontmatter routinely
// carries site metadata (layout, tags, ...) that must not get in the way.
func parseFrontmatter(yamlSrc []byte, openLine int, d *Document, res *Result) {
	var root yaml.Node
	if err := yaml.Unmarshal(yamlSrc, &root); err != nil {
		line, msg := yamlError(err.Error(), openLine)
		res.add(newDiag(SeverityError, line, "invalid frontmatter YAML: "+msg))
		return
	}
	if root.Kind == yaml.DocumentNode {
		if len(root.Content) == 0 {
			return
		}
		root = *root.Content[0]
	}
	if root.Kind == 0 || (root.Kind == yaml.ScalarNode && root.Tag == "!!null") {
		return
	}
	if root.Kind != yaml.MappingNode {
		res.add(newDiag(SeverityError, nodeLine(&root, openLine), "frontmatter must be a YAML mapping"))
		return
	}
	for i := 0; i+1 < len(root.Content); i += 2 {
		key, val := root.Content[i], root.Content[i+1]
		if key.Value != "title" {
			continue
		}
		if value, ok := scalarValue(val, "title", openLine, res); ok {
			d.Title = value
		}
	}
}

// scalarValue reads a string frontmatter value. It reports an error for a
// non-scalar node and returns false for a null node.
func scalarValue(val *yaml.Node, name string, openLine int, res *Result) (string, bool) {
	if val.Kind == yaml.ScalarNode && val.Tag == "!!null" {
		return "", false
	}
	if val.Kind != yaml.ScalarNode {
		res.add(newDiag(SeverityError, nodeLine(val, openLine),
			fmt.Sprintf("frontmatter `%s` must be a string", name)))
		return "", false
	}
	return val.Value, true
}

// nodeLine converts a yaml.Node line (1-based within the YAML content) to a
// file line, given the frontmatter opening line.
func nodeLine(n *yaml.Node, openLine int) int {
	if n.Line <= 0 {
		return openLine
	}
	return n.Line + openLine
}

var (
	yamlLineRE   = regexp.MustCompile(`\bline (\d+)`)
	yamlPrefixRE = regexp.MustCompile(`^(yaml: )?(line \d+: )?`)
)

// yamlError turns a yaml error into a file line and a message. The parser
// counts lines within the frontmatter; the diagnostic reports the file line,
// so the parser's own "line N:" prefix is dropped from the message. When no
// line is given the frontmatter's opening line is used.
func yamlError(msg string, openLine int) (int, string) {
	line := openLine
	if m := yamlLineRE.FindStringSubmatch(msg); m != nil {
		if n, err := strconv.Atoi(m[1]); err == nil {
			line = n + openLine
		}
	}
	return line, yamlPrefixRE.ReplaceAllString(msg, "")
}
