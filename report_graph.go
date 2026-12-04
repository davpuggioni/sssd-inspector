// report_graph.go
//
// The correlation graph is built for the GUI, but the exported reports are
// what a support engineer pastes into a case: a TXT/HTML export that drops the
// relationships loses the part of the diagnosis that explains WHY a finding is
// connected to a domain, a keytab or a raw log line.
//
// The projection here is deliberately textual and small: the graph can hold
// hundreds of nodes, and a report is not a canvas. It carries the counts and a
// bounded list of relationships, plus how many were left out, so the reader
// knows the export is a summary and not the whole picture.
package main

import (
	"fmt"
	"sort"
	"strings"
)

// graphMaxEdgeLines bounds the relationships printed in a report. The graph
// itself is unbounded; a report line is not.
const graphMaxEdgeLines = 20

// graphEdgeRow is one relationship as the reports print it. The shape
// ("<kind>:<fromKind>-><toKind>") lives once, in ShapeLines, instead of being
// repeated on every row.
type graphEdgeRow struct {
	Kind string // edge kind as emitted by the graph builder
	From string // "<fromKind> <label>"
	To   string // "<toKind> <label>"
}

// graphView is the report projection of the correlation graph.
type graphView struct {
	Nodes      int
	Edges      int
	KindLines  []string // "entity=4" — node counts per layer
	ShapeLines []string // "entity_to_finding:entity->finding=4" — edge kinds
	EdgeRows   []graphEdgeRow
	Omitted    int // relationships beyond graphMaxEdgeLines
}

// Empty reports whether there is nothing to show. A report with no graph must
// not grow an empty section.
func (v graphView) Empty() bool { return v.Nodes == 0 && v.Edges == 0 }

// graphViewOf projects the graph of a report for the text and HTML exports.
func graphViewOf(rep ReportData) graphView {
	g := rep.Graph
	kinds := graphNodeKinds(g)
	labels := graphNodeLabels(g)

	counts := map[string]int{"entity": len(g.Entities), "finding": len(g.Findings), "source": len(g.Sources)}
	view := graphView{Nodes: len(g.Entities) + len(g.Findings) + len(g.Sources), Edges: len(g.Edges)}
	for _, kind := range []string{"entity", "finding", "source"} {
		if counts[kind] > 0 {
			view.KindLines = append(view.KindLines, fmt.Sprintf("%s=%d", kind, counts[kind]))
		}
	}

	shapes := map[string]int{}
	for _, edge := range g.Edges {
		shapes[edgeShape(edge, kinds)]++
	}
	for _, shape := range sortedCountKeys(shapes) {
		view.ShapeLines = append(view.ShapeLines, fmt.Sprintf("%s=%d", shape, shapes[shape]))
	}

	for i, edge := range g.Edges {
		if i >= graphMaxEdgeLines {
			view.Omitted++
			continue
		}
		view.EdgeRows = append(view.EdgeRows, graphEdgeRow{
			Kind: edge.Kind,
			From: fmt.Sprintf("%s %s", kindsLabel(kinds, edge.From), labels[edge.From]),
			To:   fmt.Sprintf("%s %s", kindsLabel(kinds, edge.To), labels[edge.To]),
		})
	}
	return view
}

// graphSummaryLines renders the TXT report section. It returns no lines when
// the report has no graph, so the section disappears instead of printing an
// empty shell.
func graphSummaryLines(rep ReportData) []string {
	view := graphViewOf(rep)
	if view.Empty() {
		return nil
	}
	lines := []string{fmt.Sprintf(" Nodes: %d (%s), relationships: %d",
		view.Nodes, strings.Join(view.KindLines, ", "), view.Edges)}
	if len(view.ShapeLines) > 0 {
		lines = append(lines, " Shapes: "+strings.Join(view.ShapeLines, ", "))
	}
	for _, row := range view.EdgeRows {
		lines = append(lines, fmt.Sprintf(" - %s -> %s [%s]", row.From, row.To, row.Kind))
	}
	if view.Omitted > 0 {
		lines = append(lines, fmt.Sprintf(" ... %d more relationship(s) not listed (the JSON export carries the full graph)",
			view.Omitted))
	}
	return lines
}

// graphNodeKinds maps every node ID to its layer. An edge may name a node the
// graph never emitted (a bug, but one a report must survive): those endpoints
// render as "?" instead of being dropped silently.
func graphNodeKinds(g CorrelationGraph) map[string]string {
	kinds := make(map[string]string, len(g.Entities)+len(g.Findings)+len(g.Sources))
	for _, e := range g.Entities {
		kinds[e.ID] = "entity"
	}
	for _, f := range g.Findings {
		kinds[f.ID] = "finding"
	}
	for _, s := range g.Sources {
		kinds[s.ID] = "source"
	}
	return kinds
}

// kindsLabel returns the layer of a node, or "?" when the edge points at a
// node the graph does not contain.
func kindsLabel(kinds map[string]string, id string) string {
	if kind, ok := kinds[id]; ok {
		return kind
	}
	return "?"
}

// graphNodeLabels maps every node ID to a short human label.
func graphNodeLabels(g CorrelationGraph) map[string]string {
	labels := make(map[string]string, len(g.Entities)+len(g.Findings)+len(g.Sources))
	for _, e := range g.Entities {
		label := e.Label
		if label == "" {
			label = e.Value
		}
		labels[e.ID] = label
	}
	for _, f := range g.Findings {
		labels[f.ID] = f.Message
	}
	for _, s := range g.Sources {
		location := s.SourcePath
		if s.SourceLine > 0 {
			location = fmt.Sprintf("%s:%d", s.SourcePath, s.SourceLine)
		}
		labels[s.ID] = location
	}
	return labels
}

// edgeShape is the stable description of one relationship: what connects what
// to what. It is the unit the golden manifests pin, because a rewiring that
// keeps every finding identical is invisible to a rule_id list.
func edgeShape(edge GraphEdge, kinds map[string]string) string {
	return fmt.Sprintf("%s:%s->%s", edge.Kind, kindsLabel(kinds, edge.From), kindsLabel(kinds, edge.To))
}

// graphFingerprint returns the counts that pin a graph: nodes per layer and
// relationships per shape.
//
// It is the report projection with the labels dropped, not a second counting
// pass: the golden manifests and the reports then cannot disagree about how a
// relationship is named.
func graphFingerprint(g CorrelationGraph) (nodeKinds, edgeShapes []string) {
	view := graphViewOf(ReportData{Graph: g})
	return view.KindLines, view.ShapeLines
}

// sortedCountKeys returns the map keys in a stable order, so a fingerprint
// does not depend on Go's map iteration.
func sortedCountKeys(m map[string]int) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
