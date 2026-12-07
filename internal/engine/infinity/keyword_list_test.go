//
//  Copyright 2026 The InfiniFlow Authors. All Rights Reserved.
//
//  Licensed under the Apache License, Version 2.0 (the "License");
//  you may not use this file except in compliance with the License.
//  You may obtain a copy of the License at
//
//      http://www.apache.org/licenses/LICENSE-2.0
//
//  Unless required by applicable law or agreed to in writing, software
//  distributed under the License is distributed on an "AS IS" BASIS,
//  WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
//  See the License for the specific language governing permissions and
//  limitations under the License.
//

package infinity

import (
	"reflect"
	"testing"

	"ragflow/internal/common"
	"ragflow/internal/engine/types"
)

func TestWithIDTieBreaker(t *testing.T) {
	t.Run("appends id asc without mutating input", func(t *testing.T) {
		orig := (&types.OrderByExpr{}).
			Asc("chunk_order_int").
			Asc("page_num_int").
			Asc("top_int").
			Desc("create_timestamp_flt")

		got := withIDTieBreaker(orig, true)
		want := []types.OrderByField{
			{Field: "chunk_order_int", Type: types.SortAsc},
			{Field: "page_num_int", Type: types.SortAsc},
			{Field: "top_int", Type: types.SortAsc},
			{Field: "create_timestamp_flt", Type: types.SortDesc},
			{Field: "id", Type: types.SortAsc},
		}
		if !reflect.DeepEqual(got.Fields, want) {
			t.Fatalf("withIDTieBreaker() = %#v, want %#v", got.Fields, want)
		}
		if len(orig.Fields) != 4 {
			t.Fatalf("original OrderBy mutated: len = %d, want 4", len(orig.Fields))
		}
	})

	t.Run("does not duplicate existing id sort", func(t *testing.T) {
		orig := (&types.OrderByExpr{}).Desc("create_timestamp_flt").Desc("id")
		got := withIDTieBreaker(orig, true)
		if got != orig {
			t.Fatalf("expected original OrderBy when id is already present")
		}
	})

	t.Run("skips when includeID is false or order is empty", func(t *testing.T) {
		orig := (&types.OrderByExpr{}).Asc("name")
		if got := withIDTieBreaker(orig, false); got != orig {
			t.Fatalf("expected unchanged OrderBy when includeID is false")
		}
		if got := withIDTieBreaker(nil, true); got != nil {
			t.Fatalf("expected nil for nil OrderBy")
		}
		empty := &types.OrderByExpr{}
		if got := withIDTieBreaker(empty, true); got != empty {
			t.Fatalf("expected unchanged empty OrderBy")
		}
	})
}

func TestTotalSearchTableCount(t *testing.T) {
	cases := []struct {
		name       string
		indexNames []string
		kbIDs      []string
		want       int
	}{
		{"single chunk table", []string{"ragflow_t1"}, []string{"kb1"}, 1},
		{"multiple kb tables", []string{"ragflow_t1"}, []string{"kb1", "kb2"}, 2},
		{"multiple indexes and kbs", []string{"ragflow_t1", "ragflow_t2"}, []string{"kb1", "kb2"}, 4},
		{"doc meta ignores kbIDs", []string{"ragflow_doc_meta_t1"}, []string{"kb1", "kb2"}, 1},
		{"empty kbIDs counts index once", []string{"skill_t1"}, nil, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := totalSearchTableCount(tc.indexNames, tc.kbIDs); got != tc.want {
				t.Fatalf("totalSearchTableCount(%v, %v) = %d, want %d", tc.indexNames, tc.kbIDs, got, tc.want)
			}
		})
	}
}

func TestKeywordListScoreExpr(t *testing.T) {
	if got, want := keywordListScoreExpr(false, false), "score() + "+common.PAGERANK_FLD; got != want {
		t.Fatalf("chunk score expr = %q, want %q", got, want)
	}
	if got := keywordListScoreExpr(true, false); got != "score()" {
		t.Fatalf("skill score expr = %q, want score()", got)
	}
	if got := keywordListScoreExpr(false, true); got != "score()" {
		t.Fatalf("memory score expr = %q, want score()", got)
	}
}

func TestBuildKeywordListCountPredicate(t *testing.T) {
	got := buildKeywordListCountPredicate("content^2,title", "it's a test", "30%", "doc_id='d1' AND available_int=1")
	want := "(doc_id='d1' AND available_int=1) AND filter_fulltext('content^2,title', 'it''s a test', 'minimum_should_match=30%')"
	if got != want {
		t.Fatalf("predicate = %q, want %q", got, want)
	}

	gotNoFilter := buildKeywordListCountPredicate("content", "alpha", "0%", "")
	wantNoFilter := "filter_fulltext('content', 'alpha', 'minimum_should_match=0%')"
	if gotNoFilter != wantNoFilter {
		t.Fatalf("predicate without filter = %q, want %q", gotNoFilter, wantNoFilter)
	}
}

func TestSumInfinityCountColumn(t *testing.T) {
	// Infinity may return one partial count per full-text segment.
	data := map[string][]interface{}{
		keywordListCountColumn: {int64(8192), int64(813)},
	}
	if got := sumInfinityCountColumn(data, keywordListCountColumn); got != 9005 {
		t.Fatalf("sumInfinityCountColumn() = %d, want 9005", got)
	}

	fallback := map[string][]interface{}{
		"count(star)": {int32(100), float64(89)},
	}
	if got := sumInfinityCountColumn(fallback, keywordListCountColumn); got != 189 {
		t.Fatalf("sumInfinityCountColumn(fallback) = %d, want 189", got)
	}
}

func TestApplyKeywordListOrdering(t *testing.T) {
	t.Run("reuses db score and breaks ties by id asc", func(t *testing.T) {
		chunks := []map[string]interface{}{
			{"id": "c-3", "SCORE": 1.0, common.PAGERANK_FLD: 100, keywordListScoreColumn: 101.0},
			{"id": "c-1", "SCORE": 1.0, common.PAGERANK_FLD: 100, keywordListScoreColumn: 101.0},
			{"id": "c-2", "SCORE": 1.0, common.PAGERANK_FLD: 100, keywordListScoreColumn: 101.5},
		}
		got := applyKeywordListOrdering(chunks, "SCORE", 0, 10, false)
		wantIDs := []string{"c-2", "c-1", "c-3"}
		var gotIDs []string
		for _, c := range got {
			gotIDs = append(gotIDs, chunkIDString(c))
			if _, leaked := c[keywordListScoreColumn]; leaked {
				t.Fatalf("internal column %s leaked to caller", keywordListScoreColumn)
			}
		}
		if !reflect.DeepEqual(gotIDs, wantIDs) {
			t.Fatalf("ordered IDs = %v, want %v", gotIDs, wantIDs)
		}
		if got[0]["_score"] != 101.5 {
			t.Fatalf("top _score = %v, want 101.5", got[0]["_score"])
		}
	})

	t.Run("multiple tables slices offset and pageSize after global sort", func(t *testing.T) {
		chunks := []map[string]interface{}{
			{"id": "b-2", keywordListScoreColumn: 5.0},
			{"id": "a-1", keywordListScoreColumn: 5.0},
			{"id": "a-2", keywordListScoreColumn: 3.0},
			{"id": "b-1", keywordListScoreColumn: 5.0},
			{"id": "a-3", keywordListScoreColumn: 1.0},
		}
		// Global order: a-1 (5), b-1 (5), b-2 (5), a-2 (3), a-3 (1).
		got := applyKeywordListOrdering(chunks, "SCORE", 2, 2, true)
		wantIDs := []string{"b-2", "a-2"}
		var gotIDs []string
		for _, c := range got {
			gotIDs = append(gotIDs, chunkIDString(c))
		}
		if !reflect.DeepEqual(gotIDs, wantIDs) {
			t.Fatalf("page IDs = %v, want %v", gotIDs, wantIDs)
		}

		// Offset past end yields empty slice.
		empty := applyKeywordListOrdering(chunks, "SCORE", 10, 2, true)
		if len(empty) != 0 {
			t.Fatalf("expected empty slice past end, got %d rows", len(empty))
		}
	})
}
