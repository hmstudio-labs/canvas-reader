// Package validate screens tool calls before they reach the Figma plugin.
// Every rule here mirrors what the plugin can actually execute, so a call
// that passes Check will not fail on argument shape alone.
package validate

import (
	"fmt"
	"regexp"
	"strings"
)

// nodeIDPattern accepts Figma's two node ID spellings:
//
//	plain:     "4029:12345"
//	compound:  "I2167:9091;186:1579;186:1745" (instances and variants)
var nodeIDPattern = regexp.MustCompile(`^I?\d+:\d+(;\d+:\d+)*$`)

// IsNodeID reports whether s is a well-formed Figma node ID.
func IsNodeID(s string) bool {
	return nodeIDPattern.MatchString(s)
}

// NormalizeID rewrites hyphen-separated node IDs ("4029-12345", an LLM
// habit) to the colon format ("4029:12345"). Strings that already contain
// a colon, or whose hyphen-to-colon form is not a valid ID, are returned
// unchanged.
func NormalizeID(s string) string {
	if strings.Contains(s, "-") && !strings.Contains(s, ":") {
		if candidate := strings.ReplaceAll(s, "-", ":"); nodeIDPattern.MatchString(candidate) {
			return candidate
		}
	}
	return s
}

// Check inspects one tool call against the argument rules for that tool.
// It returns a human-readable problem description, or "" when the call is
// well-formed.
func Check(tool string, nodeIDs []string, params map[string]any) string {
	switch tool {
	case "get_node", "get_reactions":
		if len(nodeIDs) == 0 || nodeIDs[0] == "" {
			return "missing nodeId"
		}
		if !IsNodeID(nodeIDs[0]) {
			return invalidNodeID(nodeIDs[0])
		}

	case "get_nodes_info":
		if len(nodeIDs) == 0 {
			return "missing nodeIds — pass at least one node ID"
		}
		if msg := allNodeIDsValid(nodeIDs); msg != "" {
			return msg
		}

	case "export_frames_to_pdf":
		if len(nodeIDs) == 0 {
			return "missing nodeIds — pass at least one frame ID"
		}
		if msg := allNodeIDsValid(nodeIDs); msg != "" {
			return msg
		}

	case "get_screenshot":
		if msg := allNodeIDsValid(nodeIDs); msg != "" {
			return msg
		}
		if format, ok := params["format"].(string); ok && !isExportFormat(format) {
			return fmt.Sprintf("unsupported export format %q — use PNG, SVG, JPG, or PDF", format)
		}

	case "save_screenshots":
		items, ok := params["items"]
		if !ok {
			return "missing items"
		}
		itemList, ok := items.([]interface{})
		if !ok || len(itemList) == 0 {
			return "items must be a non-empty array of {nodeId, outputPath} objects"
		}
		for i, item := range itemList {
			m, ok := item.(map[string]interface{})
			if !ok {
				return fmt.Sprintf("items[%d] is not an object", i)
			}
			nodeID, _ := m["nodeId"].(string)
			if !IsNodeID(nodeID) {
				return fmt.Sprintf("items[%d].nodeId is not valid — expected digits:digits like 123:456", i)
			}
			outputPath, _ := m["outputPath"].(string)
			if outputPath == "" {
				return fmt.Sprintf("items[%d] is missing outputPath", i)
			}
		}

	case "get_design_context":
		if depth, ok := params["depth"].(float64); ok && depth < 0 {
			return "depth cannot be negative"
		}
		if detail, ok := params["detail"].(string); ok && detail != "" {
			switch detail {
			case "minimal", "compact", "full":
			default:
				return fmt.Sprintf("unsupported detail %q — use minimal, compact, or full", detail)
			}
		}

	case "search_nodes":
		query, _ := params["query"].(string)
		if query == "" {
			return "missing query"
		}
		if nodeID, ok := params["nodeId"].(string); ok && nodeID != "" && !IsNodeID(nodeID) {
			return invalidNodeID(nodeID)
		}
		if limit, ok := params["limit"].(float64); ok && limit <= 0 {
			return "limit must be greater than zero"
		}

	case "scan_text_nodes", "scan_nodes_by_types":
		nodeID, _ := params["nodeId"].(string)
		if nodeID == "" {
			return "missing nodeId"
		}
		if !IsNodeID(nodeID) {
			return invalidNodeID(nodeID)
		}
		if tool == "scan_nodes_by_types" {
			types, ok := params["types"].([]interface{})
			if !ok || len(types) == 0 {
				return "types must be a non-empty array of node type names"
			}
		}
	}

	return ""
}

// invalidNodeID formats the standard complaint about a malformed node ID.
func invalidNodeID(s string) string {
	return fmt.Sprintf("node ID %q is not valid — expected digits:digits like 123:456", s)
}

// allNodeIDsValid returns the invalidNodeID message for the first bad ID in
// the list, or "" if every ID parses.
func allNodeIDsValid(nodeIDs []string) string {
	for _, id := range nodeIDs {
		if !IsNodeID(id) {
			return invalidNodeID(id)
		}
	}
	return ""
}

// isExportFormat reports whether f is one of the plugin's export formats.
func isExportFormat(f string) bool {
	switch f {
	case "PNG", "SVG", "JPG", "PDF":
		return true
	}
	return false
}
