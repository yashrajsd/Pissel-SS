package models

import "testing"

func TestBoundingBoxGeometry(t *testing.T) {
	a := BoundingBox{X: 10, Y: 20, Width: 100, Height: 40}
	b := BoundingBox{X: 60, Y: 30, Width: 80, Height: 50}

	if a.Right() != 110 || a.Bottom() != 60 {
		t.Fatalf("unexpected edges: right=%d bottom=%d", a.Right(), a.Bottom())
	}
	if a.Area() != 4000 {
		t.Fatalf("unexpected area: %d", a.Area())
	}
	if !a.Intersects(b) {
		t.Fatalf("expected a and b to intersect")
	}
	if got := a.VerticalOverlap(b); got != 30 {
		t.Fatalf("expected vertical overlap 30, got %d", got)
	}
	if got := a.HorizontalGap(b); got != -50 {
		t.Fatalf("expected horizontal gap -50 (overlap), got %d", got)
	}
	u := a.Union(b)
	wantU := BoundingBox{X: 10, Y: 20, Width: 130, Height: 60}
	if u != wantU {
		t.Fatalf("expected union %+v, got %+v", wantU, u)
	}

	c := BoundingBox{X: 150, Y: 20, Width: 50, Height: 40}
	if got := a.HorizontalGap(c); got != 40 {
		t.Fatalf("expected horizontal gap 40, got %d", got)
	}
	if a.Intersects(c) {
		t.Fatalf("expected a and c not to intersect")
	}
	empty := BoundingBox{X: 5, Y: 5, Width: 0, Height: 10}
	if !empty.IsEmpty() || empty.Area() != 0 {
		t.Fatalf("expected zero-width box to be empty")
	}
}

func TestElementMetadataHelpers(t *testing.T) {
	var el Element
	if el.GetMetaString("lang") != "" || el.GetMetaInt("level") != 0 {
		t.Fatalf("expected zero values for nil metadata")
	}
	el.SetMeta("lang", "go")
	el.SetMeta("level", float64(2)) // simulates JSON decode
	if el.GetMetaString("lang") != "go" {
		t.Fatalf("expected lang=go")
	}
	if el.GetMetaInt("level") != 2 {
		t.Fatalf("expected level=2")
	}
}
