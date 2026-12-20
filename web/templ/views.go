// Package views holds the server-rendered dashboard components generated from
// .templ sources. Client scripts are limited to the external flow/live files.
package views

import (
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strings"

	"github.com/a-h/templ"
	"github.com/denisaditya0/gokata/graph"
	"github.com/denisaditya0/gokata/store"
	"github.com/denisaditya0/gokata/suite"
	"github.com/denisaditya0/gokata/web/components/icon"
)

func navIcon(name string) templ.Component {
	return icon.Icon(name)(icon.Props{
		Class:      "size-4",
		Attributes: templ.Attributes{"aria-hidden": "true"},
	})
}

// JourneyView is the rendered dashboard state: filtered flows, a simple
// layered flow map, and suite-only coverage gaps.
type JourneyView struct {
	Flows         []graph.Scenario
	Nodes         []JourneyNode
	Edges         []JourneyEdge
	Gaps          []GapItem
	FlowCount     int
	PageCount     int
	ActionCount   int
	GapCount      int
	Width         int
	Height        int
	RootY         int
	RootH         int
	BackwardCount int
	Service       string
	Filters       map[string]string
	Buckets       map[string][]string
	Namespaces    []string
	Query         string
	SelectedID    string
	SelectedSvc   string
	SelectedEP    string
	SelectedCond  string
	SelectedFlows []graph.Scenario
}

type JourneyNode struct {
	ID           string
	Label        string
	Service      string
	Endpoint     string
	Condition    string
	X, Y         int
	W, H         int
	Gap          bool
	Selected     bool
	Connected    bool
	Uses         int
	BarY         int
	BarH         int
	ServiceClass string
}

type JourneyEdge struct {
	Path     string
	Cross    bool
	Gap      bool
	Entry    bool
	Backward bool
	Selected bool
	Weight   int
	Width    int
	FromID   string
	ToID     string
}

type GapItem struct {
	Kind    string
	Where   string
	Detail  string
	Service string
}

func filteredFlows(j graph.Journey, service string, filters map[string]string, search string) []graph.Scenario {
	q := strings.ToLower(strings.TrimSpace(search))
	out := []graph.Scenario{}
	for _, sc := range j.Scenarios {
		if !matches(sc, service, filters) {
			continue
		}
		if q != "" && !scScenarioMatches(sc, q) {
			continue
		}
		out = append(out, sc)
	}
	return out
}

func scScenarioMatches(sc graph.Scenario, q string) bool {
	parts := []string{sc.Name, sc.Service}
	parts = append(parts, sc.Services...)
	parts = append(parts, sc.Labels...)
	for _, st := range sc.Steps {
		parts = append(parts, st.Service, st.Endpoint, st.Condition)
	}
	for _, p := range parts {
		if strings.Contains(strings.ToLower(p), q) {
			return true
		}
	}
	return false
}

func buildJourneyView(j graph.Journey, cov graph.Coverage, service string, filters map[string]string, search, selectedNode string) JourneyView {
	v := JourneyView{
		Service: service, Filters: filters, Query: strings.TrimSpace(search),
		Buckets: labelBuckets(j), SelectedID: selectedNode,
	}
	v.Namespaces = labelNamespaces(v.Buckets)
	v.Flows = filteredFlows(j, service, filters, search)
	v.FlowCount = len(v.Flows)

	services := map[string]bool{}
	for _, sc := range v.Flows {
		for _, s := range sc.Services {
			services[s] = true
		}
	}
	v.PageCount = len(services)

	nodes := make(map[string]graph.Node, len(j.Nodes))
	for _, n := range j.Nodes {
		nodes[n.ID] = n
	}
	// Columns are services in a stable order derived from the whole suite's
	// cross-service transitions (not the filtered view or file order). Filtering
	// hides columns but never reorders what remains.
	globalOrder := orderServices(j)
	globalRank := map[string]int{}
	for i, name := range globalOrder {
		globalRank[name] = i
	}
	visibleServices := map[string]bool{}
	for _, sc := range v.Flows {
		for _, st := range sc.Steps {
			visibleServices[st.Service] = true
		}
	}
	visibleNames := make([]string, 0, len(visibleServices))
	for name := range visibleServices {
		visibleNames = append(visibleNames, name)
	}
	sort.Slice(visibleNames, func(a, b int) bool {
		ra, oka := globalRank[visibleNames[a]]
		rb, okb := globalRank[visibleNames[b]]
		if oka != okb {
			return oka
		}
		if ra != rb {
			return ra < rb
		}
		return visibleNames[a] < visibleNames[b]
	})
	serviceLayers := map[string]int{}
	for i, name := range visibleNames {
		serviceLayers[name] = i
	}
	layerOf := map[string]int{}
	asserts := map[string]int{}
	uses := map[string]int{}
	for _, sc := range v.Flows {
		seenInFlow := map[string]bool{}
		for _, st := range sc.Steps {
			layer := serviceLayers[st.Service]
			layerOf[st.Node] = layer
			asserts[st.Node] += len(st.Asserts)
			if !seenInFlow[st.Node] {
				seenInFlow[st.Node] = true
				uses[st.Node]++
			}
		}
	}
	maxUses := 1
	for _, count := range uses {
		if count > maxUses {
			maxUses = count
		}
	}
	// One Sankey weight unit: node bar heights and link band thicknesses share
	// it so a link's band matches the bar span it consumes.
	unit := 56 / maxUses
	if unit > 20 {
		unit = 20
	}
	if unit < 8 {
		unit = 8
	}
	byLayer := map[int][]string{}
	for id, layer := range layerOf {
		byLayer[layer] = append(byLayer[layer], id)
	}
	layers := make([]int, 0, len(byLayer))
	for layer := range byLayer {
		layers = append(layers, layer)
	}
	sort.Ints(layers)
	// Order each layer like a layered graph: stable initial order, then bring
	// nodes next to their neighbours in the previous/next layer (barycenter)
	// to shorten bands and reduce crossing gaps.
	adj := map[string]map[string]bool{}
	for _, sc := range v.Flows {
		for i := 1; i < len(sc.Steps); i++ {
			a, b := sc.Steps[i-1].Node, sc.Steps[i].Node
			if a == b {
				continue
			}
			if adj[a] == nil {
				adj[a] = map[string]bool{}
			}
			if adj[b] == nil {
				adj[b] = map[string]bool{}
			}
			adj[a][b], adj[b][a] = true, true
		}
	}
	serviceRank := func(id string) int {
		if rank, ok := globalRank[nodes[id].Service]; ok {
			return rank
		}
		return len(globalOrder)
	}
	for _, layer := range layers {
		ids := byLayer[layer]
		sort.Slice(ids, func(a, b int) bool {
			if serviceRank(ids[a]) != serviceRank(ids[b]) {
				return serviceRank(ids[a]) < serviceRank(ids[b])
			}
			na, nb := nodes[ids[a]], nodes[ids[b]]
			if na.Service != nb.Service {
				return na.Service < nb.Service
			}
			if na.Endpoint != nb.Endpoint {
				return na.Endpoint < nb.Endpoint
			}
			if na.Condition != nb.Condition {
				return na.Condition < nb.Condition
			}
			return ids[a] < ids[b]
		})
	}
	orderOf := map[int]map[string]int{}
	refreshOrder := func(layer int) {
		m := map[string]int{}
		for i, id := range byLayer[layer] {
			m[id] = i
		}
		orderOf[layer] = m
	}
	for _, layer := range layers {
		refreshOrder(layer)
	}
	barycenter := func(id string, neighborOrder map[string]int) float64 {
		sum, count := 0, 0
		for other := range adj[id] {
			if index, ok := neighborOrder[other]; ok {
				sum += index
				count++
			}
		}
		if count == 0 {
			return -1
		}
		return float64(sum) / float64(count)
	}
	orderBy := func(layer, neighbor int) {
		neighborOrder := orderOf[neighbor]
		sort.SliceStable(byLayer[layer], func(a, b int) bool {
			// Keep each service contiguous in the same order on every layer;
			// only reorder neighbours within the service group.
			if serviceRank(byLayer[layer][a]) != serviceRank(byLayer[layer][b]) {
				return serviceRank(byLayer[layer][a]) < serviceRank(byLayer[layer][b])
			}
			return barycenter(byLayer[layer][a], neighborOrder) <
				barycenter(byLayer[layer][b], neighborOrder)
		})
		refreshOrder(layer)
	}
	for pass := 0; pass < 2; pass++ {
		for i := 1; i < len(layers); i++ {
			orderBy(layers[i], layers[i-1])
		}
		for i := len(layers) - 2; i >= 0; i-- {
			orderBy(layers[i], layers[i+1])
		}
	}
	maxRows := 0
	pos := map[string]JourneyNode{}
	for _, layer := range layers {
		ids := byLayer[layer]
		if len(ids) > maxRows {
			maxRows = len(ids)
		}
		for row, id := range ids {
			n := nodes[id]
			label := n.Endpoint
			if n.Condition != "" {
				label += " / " + n.Condition
			}
			const rowH = 58
			rowY := 50 + row*74
			barH := uses[id] * unit
			if barH < 12 {
				barH = 12
			}
			if barH > rowH {
				barH = rowH
			}
			item := JourneyNode{
				ID: id, Label: shorten(label, 28), Service: n.Service,
				Endpoint: n.Endpoint, Condition: n.Condition,
				X: 166 + layer*260, Y: rowY, W: 10, H: rowH,
				Gap: asserts[id] == 0, Uses: uses[id], Selected: id == selectedNode,
				BarY: rowY + (rowH-barH)/2, BarH: barH,
				ServiceClass: fmt.Sprintf("svc-%d", serviceRank(id)%8),
			}
			v.Nodes = append(v.Nodes, item)
			pos[id] = item
		}
	}
	v.ActionCount = len(v.Nodes)
	maxLayerSeen := 0
	if len(layers) > 0 {
		maxLayerSeen = layers[len(layers)-1]
	}
	v.Width = 166 + maxLayerSeen*260 + 250
	if v.Width < 920 {
		v.Width = 920
	}
	v.Height = 50 + maxRows*74 + 30
	if v.Height < 300 {
		v.Height = 300
	}
	v.RootY = v.Height / 2

	flowNames := map[string]bool{}
	firstWeight := map[string]int{}
	firstOrder := []string{}
	for _, sc := range v.Flows {
		flowNames[sc.Name] = true
		if len(sc.Steps) == 0 {
			continue
		}
		first := sc.Steps[0].Node
		if _, ok := pos[first]; !ok {
			continue
		}
		if firstWeight[first] == 0 {
			firstOrder = append(firstOrder, first)
		}
		firstWeight[first]++
	}
	entryTotal := 0
	for _, first := range firstOrder {
		to := pos[first]
		weight := firstWeight[first]
		entryTotal += weight
		v.Edges = append(v.Edges, JourneyEdge{
			Entry: true, ToID: first, Gap: to.Gap, Weight: weight,
		})
	}
	v.RootH = entryTotal * unit
	if v.RootH < 16 {
		v.RootH = 16
	}
	type hop struct{ from, to string }
	hopWeight := map[hop]int{}
	hopOrder := []hop{}
	hopCross := map[hop]bool{}
	for _, e := range j.Edges {
		if !flowNames[e.Scenario] {
			continue
		}
		_, okFrom := pos[e.From]
		_, okTo := pos[e.To]
		if !okFrom || !okTo || e.From == e.To {
			continue
		}
		// A journey is the movement between services; keep same-service steps
		// in the column without drawing a weird loop back inside it.
		if pos[e.From].Service == pos[e.To].Service {
			continue
		}
		key := hop{from: e.From, to: e.To}
		if hopWeight[key] == 0 {
			hopOrder = append(hopOrder, key)
		}
		hopWeight[key]++
		if e.Cross {
			hopCross[key] = true
		}
	}
	for _, key := range hopOrder {
		from, to := pos[key.from], pos[key.to]
		backward := globalRank[from.Service] > globalRank[to.Service]
		if backward {
			v.BackwardCount++
		}
		v.Edges = append(v.Edges, JourneyEdge{
			FromID: key.from, ToID: key.to, Cross: hopCross[key],
			Gap: from.Gap || to.Gap, Weight: hopWeight[key], Backward: backward,
		})
	}
	if selectedNode != "" {
		connected := map[string]bool{}
		for i := range v.Edges {
			e := &v.Edges[i]
			if e.FromID == selectedNode || e.ToID == selectedNode {
				e.Selected = true
				if e.FromID == selectedNode && e.ToID != "" {
					connected[e.ToID] = true
				}
				if e.ToID == selectedNode && e.FromID != "" {
					connected[e.FromID] = true
				}
			}
		}
		for i := range v.Nodes {
			if connected[v.Nodes[i].ID] {
				v.Nodes[i].Connected = true
			}
		}
	}
	layoutEdges(&v, pos, unit)

	if v.SelectedID != "" {
		for _, node := range v.Nodes {
			if node.ID != v.SelectedID {
				continue
			}
			v.SelectedSvc, v.SelectedEP, v.SelectedCond = node.Service, node.Endpoint, node.Condition
			for _, sc := range v.Flows {
				for _, st := range sc.Steps {
					if st.Node == node.ID {
						v.SelectedFlows = append(v.SelectedFlows, sc)
						break
					}
				}
			}
		}
		if v.SelectedSvc == "" {
			v.SelectedID = ""
		}
	}

	v.Gaps = journeyGaps(v, cov, service, strings.ToLower(v.Query))
	v.GapCount = len(v.Gaps)
	return v
}

// layoutEdges stacks link bands along each node bar's outgoing/incoming edge
// and sizes each band by the same unit as the bars.
func layoutEdges(v *JourneyView, pos map[string]JourneyNode, unit int) {
	fromY := make([]int, len(v.Edges))
	toY := make([]int, len(v.Edges))
	incoming := map[string][]int{}
	outgoing := map[string][]int{}
	entry := []int{}
	for i, e := range v.Edges {
		if e.Entry {
			entry = append(entry, i)
			incoming[e.ToID] = append(incoming[e.ToID], i)
			continue
		}
		outgoing[e.FromID] = append(outgoing[e.FromID], i)
		incoming[e.ToID] = append(incoming[e.ToID], i)
	}
	cursor := v.RootY - v.RootH/2
	for _, idx := range entry {
		fill := v.Edges[idx].Weight * unit
		fromY[idx] = cursor + fill/2
		cursor += fill
	}
	for _, node := range v.Nodes {
		ids := incoming[node.ID]
		total := 0
		for _, idx := range ids {
			total += v.Edges[idx].Weight * unit
		}
		cursor := node.BarY + (node.BarH-total)/2
		for _, idx := range ids {
			fill := v.Edges[idx].Weight * unit
			toY[idx] = cursor + fill/2
			cursor += fill
		}
		ids = outgoing[node.ID]
		total = 0
		for _, idx := range ids {
			total += v.Edges[idx].Weight * unit
		}
		cursor = node.BarY + (node.BarH-total)/2
		for _, idx := range ids {
			fill := v.Edges[idx].Weight * unit
			fromY[idx] = cursor + fill/2
			cursor += fill
		}
	}
	backIdx := 0
	for i := range v.Edges {
		e := &v.Edges[i]
		to := pos[e.ToID]
		if e.Backward {
			from := pos[e.FromID]
			x1 := from.X
			y1 := fromY[i]
			x2 := to.X + to.W
			y2 := toY[i]
			dy := y1 - y2
			if dy < 0 {
				dy = -dy
			}
			if from.X-to.X <= 280 && dy <= 16 {
				e.Path = fmt.Sprintf("M %d %d L %d %d", x1, y1, x2, y2)
			} else {
				laneY := 14 + backIdx*12
				backIdx++
				e.Path = fmt.Sprintf("M %d %d C %d %d, %d %d, %d %d L %d %d C %d %d, %d %d, %d %d",
					x1, y1, x1-30, y1, x1-30, laneY, x1-50, laneY,
					x2+50, laneY, x2+30, laneY, x2+30, y2, x2, y2)
			}
			e.Width = e.Weight * unit
			if e.Width < 4 {
				e.Width = 4
			}
			continue
		}
		x2 := to.X
		y2 := toY[i]
		x1, y1 := 32, fromY[i]
		sameColumn := false
		if !e.Entry {
			from := pos[e.FromID]
			x1 = from.X + from.W
			y1 = fromY[i]
			sameColumn = from.X == to.X
		}
		dx := (x2 - x1) / 2
		if dx < 0 {
			dx = -dx
		}
		switch {
		case sameColumn:
			// Same service column: bow out to the right edge of both bars.
			right := to.X + to.W
			e.Path = fmt.Sprintf("M %d %d C %d %d, %d %d, %d %d",
				x1, y1, x1+90, y1, right+90, y2, right, y2)
		case x2 <= x1+20:
			e.Path = fmt.Sprintf("M %d %d C %d %d, %d %d, %d %d",
				x1, y1, x1+100, y1+50, x2-100, y2+50, x2, y2)
		default:
			e.Path = fmt.Sprintf("M %d %d C %d %d, %d %d, %d %d",
				x1, y1, x1+dx, y1, x2-dx, y2, x2, y2)
		}
		e.Width = e.Weight * unit
		if e.Width < 4 {
			e.Width = 4
		}
	}
}

// orderServices ranks services by cross-service transitions in the full
// suite. Strongly connected services (cycles such as checkout <-> payment)
// are condensed and kept adjacent, then components are topologically ordered
// with first-appearance/name tie-breaking for deterministic columns.
func orderServices(j graph.Journey) []string {
	firstSeen := map[string]int{}
	adj := map[string]map[string]bool{}
	for _, sc := range j.Scenarios {
		for i, st := range sc.Steps {
			if st.Service == "" {
				continue
			}
			if _, ok := firstSeen[st.Service]; !ok {
				firstSeen[st.Service] = len(firstSeen)
			}
			if adj[st.Service] == nil {
				adj[st.Service] = map[string]bool{}
			}
			if i == 0 {
				continue
			}
			from := sc.Steps[i-1].Service
			if from != "" && from != st.Service {
				if adj[from] == nil {
					adj[from] = map[string]bool{}
				}
				adj[from][st.Service] = true
			}
		}
	}
	names := make([]string, 0, len(firstSeen))
	for name := range firstSeen {
		names = append(names, name)
	}
	less := func(a, b string) bool {
		if firstSeen[a] != firstSeen[b] {
			return firstSeen[a] < firstSeen[b]
		}
		return a < b
	}
	sort.Slice(names, func(a, b int) bool { return less(names[a], names[b]) })
	nameRank := map[string]int{}
	for i, name := range names {
		nameRank[name] = i
	}

	// Tarjan SCC
	index := map[string]int{}
	low := map[string]int{}
	onStack := map[string]bool{}
	stack := []string{}
	component := map[string]int{}
	components := [][]string{}
	counter := 0
	var connect func(string)
	connect = func(v string) {
		index[v] = counter
		low[v] = counter
		counter++
		stack = append(stack, v)
		onStack[v] = true
		neighbors := make([]string, 0, len(adj[v]))
		for to := range adj[v] {
			neighbors = append(neighbors, to)
		}
		sort.Slice(neighbors, func(a, b int) bool { return less(neighbors[a], neighbors[b]) })
		for _, to := range neighbors {
			if _, seen := index[to]; !seen {
				connect(to)
				if low[to] < low[v] {
					low[v] = low[to]
				}
			} else if onStack[to] && index[to] < low[v] {
				low[v] = index[to]
			}
		}
		if low[v] != index[v] {
			return
		}
		members := []string{}
		for {
			top := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			onStack[top] = false
			component[top] = len(components)
			members = append(members, top)
			if top == v {
				break
			}
		}
		sort.Slice(members, func(a, b int) bool { return less(members[a], members[b]) })
		components = append(components, members)
	}
	for _, name := range names {
		if _, seen := index[name]; !seen {
			connect(name)
		}
	}

	compAdj := map[int]map[int]bool{}
	indegree := map[int]int{}
	compKey := map[int]int{}
	for ci, members := range components {
		best := len(names)
		for _, member := range members {
			if nameRank[member] < best {
				best = nameRank[member]
			}
		}
		compKey[ci] = best
		compAdj[ci] = map[int]bool{}
		indegree[ci] = 0
	}
	for from, tos := range adj {
		for to := range tos {
			cf, ct := component[from], component[to]
			if cf == ct || compAdj[cf][ct] {
				continue
			}
			compAdj[cf][ct] = true
			indegree[ct]++
		}
	}
	placed := map[int]bool{}
	order := make([]string, 0, len(names))
	for len(order) < len(names) {
		pick := -1
		for ci := range components {
			if placed[ci] || indegree[ci] > 0 {
				continue
			}
			if pick == -1 || compKey[ci] < compKey[pick] {
				pick = ci
			}
		}
		if pick == -1 {
			for ci := range components {
				if !placed[ci] {
					pick = ci
					break
				}
			}
		}
		placed[pick] = true
		order = append(order, components[pick]...)
		for to := range compAdj[pick] {
			if !placed[to] {
				indegree[to]--
			}
		}
	}
	return order
}

func journeyGaps(v JourneyView, cov graph.Coverage, service, q string) []GapItem {
	gaps := []GapItem{}
	keep := func(serviceValue, text string) bool {
		if service != "" && serviceValue != "" && serviceValue != service {
			return false
		}
		if q != "" && !strings.Contains(strings.ToLower(text), q) {
			return false
		}
		return true
	}
	for _, c := range cov.Conditions {
		if c.Referenced {
			continue
		}
		where := c.Service + "/" + c.Endpoint
		detail := fmt.Sprintf("condition %q has no scenario", c.Condition)
		if keep(c.Service, where+" "+detail) {
			gaps = append(gaps, GapItem{Kind: "condition", Where: where, Detail: detail, Service: c.Service})
		}
	}
	for _, k := range cov.Keywords {
		if k.Referenced {
			continue
		}
		where := k.Service + "/" + k.Endpoint
		detail := "endpoint declared but no scenario references it"
		if keep(k.Service, where+" "+detail) {
			gaps = append(gaps, GapItem{Kind: "keyword", Where: where, Detail: detail, Service: k.Service})
		}
	}
	for _, k := range cov.Keys {
		if k.Covered {
			continue
		}
		detail := "produced but never read"
		if len(k.Producers) == 0 {
			detail = "read but never produced"
		}
		if keep("", k.Key+" "+detail) {
			gaps = append(gaps, GapItem{Kind: "key", Where: k.Key, Detail: detail})
		}
	}
	for _, n := range v.Nodes {
		if !n.Gap {
			continue
		}
		where := n.Service + "/" + n.Endpoint
		detail := fmt.Sprintf("condition %q has no static assertions", n.Condition)
		if keep(n.Service, where+" "+detail) {
			gaps = append(gaps, GapItem{Kind: "step", Where: where, Detail: detail, Service: n.Service})
		}
	}
	return gaps
}

func shorten(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit-1]) + "…"
}

func intStr(v int) string { return fmt.Sprintf("%d", v) }

// runCommit shows the resolved commit once known, else the requested ref.
func runCommit(r store.Run) string {
	if r.SHA != "" {
		return r.SHA
	}
	return r.Ref
}

func flowRoute(sc graph.Scenario) string {
	parts := make([]string, 0, len(sc.Steps))
	for _, st := range sc.Steps {
		parts = append(parts, st.Service+"/"+st.Endpoint)
	}
	return strings.Join(parts, " → ")
}

func gapKindClass(g GapItem) string { return "kind-" + g.Kind }

func nodeClass(v JourneyView, n JourneyNode) string {
	class := "flow-node"
	if n.Gap {
		class += " gap"
	}
	if n.Selected {
		class += " selected"
	} else if n.Connected {
		class += " connected"
	} else if v.SelectedID != "" {
		class += " dim"
	}
	return class
}

func nodeHref(v JourneyView, n JourneyNode) string {
	if n.Selected {
		return nodeLink(v, "")
	}
	return nodeLink(v, n.ID)
}

// nodeLink keeps the current view state and selects or clears a graph node.
func nodeLink(v JourneyView, nodeID string) string {
	values := url.Values{}
	if v.Service != "" {
		values.Set("service", v.Service)
	}
	for key, value := range v.Filters {
		values.Set(key, value)
	}
	if v.Query != "" {
		values.Set("q", v.Query)
	}
	if nodeID != "" {
		values.Set("node", nodeID)
	}
	encoded := values.Encode()
	if encoded == "" {
		return "/"
	}
	return "/?" + encoded
}

func searchLink(v JourneyView, text string) string {
	values := url.Values{}
	if v.Service != "" {
		values.Set("service", v.Service)
	}
	for key, value := range v.Filters {
		values.Set(key, value)
	}
	values.Set("q", text)
	return "/?" + values.Encode()
}

func edgeClass(v JourneyView, e JourneyEdge) string {
	class := "flow-edge"
	if e.Entry {
		class += " entry"
	}
	if e.Backward {
		class += " backward"
	}
	if e.Gap {
		class += " gap"
	}
	if e.Selected {
		class += " active"
	} else if v.SelectedID != "" {
		class += " dim"
	}
	return class
}

func svgViewBox(v JourneyView) string {
	return fmt.Sprintf("0 0 %d %d", v.Width, v.Height)
}

func contextLabel(service string) string {
	if service == "" {
		return "ALL SERVICES"
	}
	return "SERVICE " + service
}

// matches implements label filtering without scripting: the page links reload
// it with query parameters, and Go decides which scenarios to show.
func matches(sc graph.Scenario, service string, filters map[string]string) bool {
	if service != "" && !contains(sc.Services, service) && sc.Service != service {
		return false
	}
	for namespace, want := range filters {
		if !contains(labelGroups(sc)[namespace], want) {
			return false
		}
	}
	return true
}

// labelGroups reads namespaced labels from the journey. Older or hand-built
// journeys may only carry flattened labels, so parse those as a fallback.
func labelGroups(sc graph.Scenario) map[string][]string {
	if len(sc.LabelGroups) > 0 {
		return sc.LabelGroups
	}
	groups := map[string][]string{}
	for _, label := range sc.Labels {
		name, value, ok := strings.Cut(label, ":")
		if ok && name != "" && value != "" {
			groups[name] = append(groups[name], value)
		}
	}
	return groups
}

func contains(values []string, want string) bool {
	for _, v := range values {
		if v == want {
			return true
		}
	}
	return false
}

func query(key, value string) string {
	return "/?" + url.QueryEscape(key) + "=" + url.QueryEscape(value)
}

func formatList(values []string) string {
	return strings.Join(values, ", ")
}

func assertLabel(a suite.Assert) string {
	if a.Desc != "" {
		return a.Desc
	}
	if a.Path != "" {
		return a.Kind + " " + a.Path
	}
	return a.Kind
}

// labelBuckets groups the flattened scenario labels by namespace so the
// dashboard can offer filters without hardcoding client label names.
func labelBuckets(j graph.Journey) map[string][]string {
	seen := map[string]map[string]bool{}
	for _, sc := range j.Scenarios {
		for name, values := range labelGroups(sc) {
			if name == "" {
				continue
			}
			if seen[name] == nil {
				seen[name] = map[string]bool{}
			}
			for _, value := range values {
				if value != "" {
					seen[name][value] = true
				}
			}
		}
	}
	buckets := map[string][]string{}
	for name, values := range seen {
		for value := range values {
			buckets[name] = append(buckets[name], value)
		}
		sort.Strings(buckets[name])
	}
	return buckets
}

func labelNamespaces(buckets map[string][]string) []string {
	names := make([]string, 0, len(buckets))
	for name := range buckets {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func sortedLabels(labels map[string][]string) []string {
	parts := []string{}
	for namespace, values := range labels {
		for _, value := range values {
			parts = append(parts, namespace+":"+value)
		}
	}
	sort.Strings(parts)
	return parts
}

func statusTone(status string) string {
	switch status {
	case "passed":
		return "success"
	case "failed", "error":
		return "destructive"
	case "timed_out":
		return "warning"
	case "queued", "running":
		return "info"
	case "cancelled":
		return "muted"
	default:
		return "outline"
	}
}

func jsonText(data json.RawMessage) string {
	if len(data) == 0 {
		return ""
	}
	return string(data)
}

func pct(rate float64) string {
	return fmt.Sprintf("%.0f%%", rate*100)
}

// liveAttr enables the external SSE listener only while a run can still emit
// events; terminal runs render the persisted timeline without scripting.
func liveAttr(status string) string {
	switch status {
	case "passed", "failed", "error", "timed_out", "cancelled":
		return "false"
	default:
		return "true"
	}
}

func statusValues() []string {
	return []string{"passed", "failed", "error", "timed_out", "cancelled", "queued", "running"}
}

func runsLink(status, label, ref string, limit, offset int) string {
	if offset < 0 {
		offset = 0
	}
	values := url.Values{}
	if status != "" {
		values.Set("status", status)
	}
	if label != "" {
		values.Set("label", label)
	}
	if ref != "" {
		values.Set("ref", ref)
	}
	values.Set("limit", fmt.Sprint(limit))
	values.Set("offset", fmt.Sprint(offset))
	return "/runs?" + values.Encode()
}
