package api

import (
	"errors"
	"reflect"
	"testing"
)

func ptrTo(s string) *string { return &s }

// pager serves fixed pages by cursor and records each call.
type pager struct {
	pages map[string][]int
	next  map[string]*string
	calls []string
	sizes []int32
	err   map[string]error
}

func (p *pager) fetch(cursor *string, size int32) ([]int, *string, error) {
	key := ""
	if cursor != nil {
		key = *cursor
	}
	p.calls = append(p.calls, key)
	p.sizes = append(p.sizes, size)
	if err := p.err[key]; err != nil {
		return nil, nil, err
	}
	return p.pages[key], p.next[key], nil
}

func TestCollect(t *testing.T) {
	three := func() *pager {
		return &pager{
			pages: map[string][]int{"": {1, 2}, "a": {3, 4}, "b": {5}},
			next:  map[string]*string{"": ptrTo("a"), "a": ptrTo("b"), "b": nil},
		}
	}
	tests := []struct {
		name      string
		p         *pager
		limit     int
		want      []int
		wantCalls []string
		wantSizes []int32
	}{
		{name: "one page", p: &pager{pages: map[string][]int{"": {1, 2}}}, want: []int{1, 2}, wantCalls: []string{""}, wantSizes: []int32{100}},
		{name: "several pages", p: three(), want: []int{1, 2, 3, 4, 5}, wantCalls: []string{"", "a", "b"}, wantSizes: []int32{100, 100, 100}},
		{name: "empty cursor ends", p: &pager{pages: map[string][]int{"": {1}}, next: map[string]*string{"": ptrTo("")}}, want: []int{1}, wantCalls: []string{""}, wantSizes: []int32{100}},
		{name: "limit below a page", p: three(), limit: 1, want: []int{1}, wantCalls: []string{""}, wantSizes: []int32{1}},
		{name: "limit at a page", p: three(), limit: 2, want: []int{1, 2}, wantCalls: []string{""}, wantSizes: []int32{2}},
		{name: "limit across pages", p: three(), limit: 3, want: []int{1, 2, 3}, wantCalls: []string{"", "a"}, wantSizes: []int32{3, 1}},
		{name: "limit above all", p: three(), limit: 100, want: []int{1, 2, 3, 4, 5}, wantCalls: []string{"", "a", "b"}, wantSizes: []int32{100, 98, 96}},
		{name: "limit above a page size", p: &pager{pages: map[string][]int{"": {1}}}, limit: 1000, want: []int{1}, wantCalls: []string{""}, wantSizes: []int32{100}},
		{name: "a server that overfills", p: &pager{pages: map[string][]int{"": {1, 2, 3}}}, limit: 2, want: []int{1, 2}, wantCalls: []string{""}, wantSizes: []int32{2}},
		{name: "empty page with a cursor", p: &pager{pages: map[string][]int{"": nil, "a": {1}}, next: map[string]*string{"": ptrTo("a")}}, want: []int{1}, wantCalls: []string{"", "a"}, wantSizes: []int32{100, 100}},
		{name: "empty", p: &pager{}, want: []int{}, wantCalls: []string{""}, wantSizes: []int32{100}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := collect(tt.limit, tt.p.fetch)
			if err != nil || !reflect.DeepEqual(got, tt.want) || !reflect.DeepEqual(tt.p.calls, tt.wantCalls) || !reflect.DeepEqual(tt.p.sizes, tt.wantSizes) {
				t.Errorf("got %v, %v; calls %v sizes %v", got, err, tt.p.calls, tt.p.sizes)
			}
		})
	}
}

func TestCollectFailures(t *testing.T) {
	boom := errors.New("boom")
	p := &pager{pages: map[string][]int{"": {1}}, next: map[string]*string{"": ptrTo("a")}, err: map[string]error{"a": boom}}
	if got, err := collect(0, p.fetch); !errors.Is(err, boom) || got != nil {
		t.Errorf("got %v, %v; want no items and the error", got, err)
	}
	for name, p := range map[string]*pager{
		"same cursor": {pages: map[string][]int{"": {1}, "a": {2}}, next: map[string]*string{"": ptrTo("a"), "a": ptrTo("a")}},
		"cycle":       {pages: map[string][]int{"": {1}, "a": {2}, "b": {3}}, next: map[string]*string{"": ptrTo("a"), "a": ptrTo("b"), "b": ptrTo("a")}},
	} {
		got, err := collect(0, p.fetch)
		if !errors.Is(err, errPaging) || got != nil || len(p.calls) > 4 {
			t.Errorf("%s: got %v, %v after %d calls", name, got, err, len(p.calls))
		}
	}
}
