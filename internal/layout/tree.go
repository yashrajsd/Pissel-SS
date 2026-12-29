package layout

import (
	"math"
	"strings"

	"github.com/yashrajsd/pissel/pkg/models"
)

// BuildSectionTree converts a flat reading-order list of elements into a hierarchical
// document tree where headings open ElementSection nodes nested by heading level
// (H1 contains H2 contains H3, etc.).
// Elements appearing before the first heading remain at the top level.
// Original bounding boxes and confidence values are preserved and rolled up to parent sections.
func BuildSectionTree(elements []*models.Element, nextID func() string) []*models.Element {
	if len(elements) == 0 {
		return []*models.Element{}
	}
	hasHeading := false
	for _, el := range elements {
		if el != nil && el.Type == models.ElementHeading {
			hasHeading = true
			break
		}
	}
	if !hasHeading {
		return elements
	}

	type stackFrame struct {
		level   int
		section *models.Element
	}

	var root []*models.Element
	var stack []stackFrame

	appendChild := func(parent *models.Element, child *models.Element) {
		parent.Children = append(parent.Children, child)
		parent.BBox = parent.BBox.Union(child.BBox)
	}

	for _, el := range elements {
		if el == nil {
			continue
		}
		if el.Type == models.ElementHeading {
			level := el.GetMetaInt("level")
			if level < 1 {
				level = 2
			}
			// Pop sections at the same or deeper level so sibling/higher headings close them.
			for len(stack) > 0 && stack[len(stack)-1].level >= level {
				finalizeSection(stack[len(stack)-1].section)
				stack = stack[:len(stack)-1]
			}
			sec := &models.Element{
				ID:         nextID(),
				Type:       models.ElementSection,
				Text:       el.Text,
				BBox:       el.BBox,
				Confidence: el.Confidence,
				Children:   []*models.Element{el},
			}
			sec.SetMeta("level", level)
			sec.SetMeta("title", el.Text)
			if len(stack) > 0 {
				appendChild(stack[len(stack)-1].section, sec)
			} else {
				root = append(root, sec)
			}
			stack = append(stack, stackFrame{level: level, section: sec})
			continue
		}

		if len(stack) > 0 {
			el.SetMeta("section", stack[len(stack)-1].section.Text)
			appendChild(stack[len(stack)-1].section, el)
		} else {
			root = append(root, el)
		}
	}

	for i := len(stack) - 1; i >= 0; i-- {
		finalizeSection(stack[i].section)
		if i > 0 {
			stack[i-1].section.BBox = stack[i-1].section.BBox.Union(stack[i].section.BBox)
		}
	}

	return root
}

func finalizeSection(sec *models.Element) {
	if sec == nil || len(sec.Children) == 0 {
		return
	}
	var boxes []models.BoundingBox
	var confSum float64
	var confN int
	for _, ch := range sec.Children {
		if ch == nil {
			continue
		}
		if !ch.BBox.IsEmpty() {
			boxes = append(boxes, ch.BBox)
		}
		if ch.Confidence > 0 {
			confSum += ch.Confidence
			confN++
		}
	}
	if len(boxes) > 0 {
		sec.BBox = models.UnionBoxes(boxes)
	}
	if confN > 0 {
		sec.Confidence = confSum / float64(confN)
	}
}

// buildListTree groups bullet or numbered list items into a hierarchical ElementList,
// nesting sub-lists when items are indented relative to their parent item.
func buildListTree(items []lineSegment, medianH float64, nextID func() string) *models.Element {
	if len(items) == 0 {
		return nil
	}
	indentStep := math.Max(medianH*1.1, 16)
	minX := items[0].BBox.X
	for _, it := range items[1:] {
		if it.BBox.X < minX {
			minX = it.BBox.X
		}
	}

	depthOf := func(x int) int {
		dx := float64(x - minX)
		if dx < indentStep*0.75 {
			return 0
		}
		return int(math.Round(dx / indentStep))
	}

	rootOrdered := reOrderedPrefix.MatchString(strings.TrimSpace(items[0].Text))
	rootList := &models.Element{
		ID:   nextID(),
		Type: models.ElementList,
	}
	rootList.SetMeta("ordered", rootOrdered)

	type listFrame struct {
		depth    int
		list     *models.Element
		lastItem *models.Element
	}
	stack := []listFrame{{depth: 0, list: rootList}}
	var allText []string

	for _, raw := range items {
		d := depthOf(raw.BBox.X)
		ordered := reOrderedPrefix.MatchString(strings.TrimSpace(raw.Text))
		allText = append(allText, strings.Repeat("  ", d)+raw.Text)

		itemEl := &models.Element{
			ID:         nextID(),
			Type:       models.ElementParagraph,
			Text:       stripListMarker(raw.Text),
			BBox:       raw.BBox,
			Confidence: raw.Confidence,
		}
		itemEl.SetMeta("list_item", true)
		itemEl.SetMeta("depth", d)

		// Unwind stack if returning to an outer nesting level.
		for len(stack) > 1 && d < stack[len(stack)-1].depth {
			finalizeList(stack[len(stack)-1].list)
			stack = stack[:len(stack)-1]
		}

		if d > stack[len(stack)-1].depth && stack[len(stack)-1].lastItem != nil {
			subList := &models.Element{
				ID:   nextID(),
				Type: models.ElementList,
			}
			subList.SetMeta("ordered", ordered)
			subList.SetMeta("depth", d)
			subList.Children = append(subList.Children, itemEl)
			parentItem := stack[len(stack)-1].lastItem
			parentItem.Children = append(parentItem.Children, subList)
			parentItem.BBox = parentItem.BBox.Union(raw.BBox)
			stack = append(stack, listFrame{depth: d, list: subList, lastItem: itemEl})
		} else {
			cur := &stack[len(stack)-1]
			cur.list.Children = append(cur.list.Children, itemEl)
			cur.lastItem = itemEl
		}
	}

	for i := len(stack) - 1; i >= 0; i-- {
		finalizeList(stack[i].list)
		if i > 0 && stack[i-1].lastItem != nil {
			stack[i-1].lastItem.BBox = stack[i-1].lastItem.BBox.Union(stack[i].list.BBox)
		}
	}

	rootList.Text = strings.Join(allText, "\n")
	return rootList
}

func finalizeList(list *models.Element) {
	if list == nil || len(list.Children) == 0 {
		return
	}
	var boxes []models.BoundingBox
	var confSum float64
	var confN int
	var textLines []string
	for _, ch := range list.Children {
		if ch == nil {
			continue
		}
		if !ch.BBox.IsEmpty() {
			boxes = append(boxes, ch.BBox)
		}
		if ch.Confidence > 0 {
			confSum += ch.Confidence
			confN++
		}
		if ch.Text != "" {
			textLines = append(textLines, ch.Text)
		}
	}
	if len(boxes) > 0 {
		list.BBox = models.UnionBoxes(boxes)
	}
	if confN > 0 {
		list.Confidence = confSum / float64(confN)
	}
	if list.Text == "" && len(textLines) > 0 {
		list.Text = strings.Join(textLines, "\n")
	}
}
