//go:build integration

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
	"context"
	"fmt"
	"reflect"
	"testing"
	"time"

	"ragflow/internal/common"
	"ragflow/internal/engine/types"

	infinity "github.com/infiniflow/infinity-go-sdk"
)

func TestKeywordListAndUnfilteredPaginationInfinity(t *testing.T) {
	ctx, eng := newTestEngine(t)
	index, dataset := "ragflow_kwlist_test_"+common.GenerateUUID(), "kb"

	db, release, err := eng.client.checkoutDatabase(ctx, "TestKeywordListAndUnfilteredPaginationInfinity")
	if err != nil {
		t.Fatal(err)
	}
	table, err := db.CreateTable(buildChunkTableName(index, dataset), infinity.TableSchema{
		{Name: "id", DataType: "varchar"},
		{Name: "doc_id", DataType: "varchar"},
		{Name: "content", DataType: "varchar"},
		{Name: "available_int", DataType: "integer", Default: 1},
		{Name: "compile_kwd", DataType: "varchar", Default: ""},
		{Name: "chunk_order_int", DataType: "integer", Default: 0},
		{Name: "page_num_int", DataType: "varchar", Default: ""},
		{Name: "top_int", DataType: "varchar", Default: ""},
		{Name: "create_timestamp_flt", DataType: "float", Default: 0.0},
		{Name: "pagerank_fea", DataType: "integer", Default: 0},
		{Name: "tag_feas", DataType: "varchar", Default: "{}"},
	}, infinity.ConflictTypeError)
	if err != nil {
		release()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		if err := eng.DropChunkStore(cleanupCtx, index, dataset); err != nil {
			t.Error(err)
		}
	})

	for _, granularity := range []string{"coarse", "fine"} {
		_, err = table.CreateIndex(
			fmt.Sprintf("ft_content_rag_%s", granularity),
			infinity.NewIndexInfo("content", infinity.IndexTypeFullText, map[string]string{"ANALYZER": "rag-" + granularity}),
			infinity.ConflictTypeIgnore,
			"",
		)
		if err != nil {
			release()
			t.Fatal(err)
		}
	}

	const totalMatching = 150
	rows := make([]map[string]any, 0, totalMatching+220)
	for i := 0; i < totalMatching; i++ {
		rows = append(rows, map[string]any{
			"id":                   fmt.Sprintf("chunk-%04d", i),
			"doc_id":               "doc-1",
			"content":              "alpha beta",
			"available_int":        1,
			"chunk_order_int":      1,
			"create_timestamp_flt": 100.0,
			"pagerank_fea":         i % 3,
		})
	}
	for i := 0; i < 189; i++ {
		rows = append(rows, map[string]any{
			"id":            fmt.Sprintf("zh-%04d", i),
			"doc_id":        "chinese",
			"content":       "温控器 热计量",
			"available_int": 1,
		})
	}
	rows = append(rows,
		map[string]any{"id": "disabled-1", "doc_id": "doc-1", "content": "alpha beta", "available_int": 0},
		map[string]any{"id": "other-doc", "doc_id": "doc-2", "content": "alpha beta", "available_int": 1},
	)
	_, err = table.Insert(rows)
	if err != nil {
		release()
		t.Fatal(err)
	}

	// Second dataset table for multi-table merged pagination.
	otherDataset := "otherkb"
	otherTable, err := db.CreateTable(buildChunkTableName(index, otherDataset), infinity.TableSchema{
		{Name: "id", DataType: "varchar"},
		{Name: "doc_id", DataType: "varchar"},
		{Name: "content", DataType: "varchar"},
		{Name: "available_int", DataType: "integer", Default: 1},
		{Name: "compile_kwd", DataType: "varchar", Default: ""},
		{Name: "pagerank_fea", DataType: "integer", Default: 0},
		{Name: "tag_feas", DataType: "varchar", Default: "{}"},
	}, infinity.ConflictTypeError)
	if err != nil {
		release()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		if err := eng.DropChunkStore(cleanupCtx, index, otherDataset); err != nil {
			t.Error(err)
		}
	})
	for _, granularity := range []string{"coarse", "fine"} {
		_, err = otherTable.CreateIndex(
			fmt.Sprintf("ft_content_rag_%s", granularity),
			infinity.NewIndexInfo("content", infinity.IndexTypeFullText, map[string]string{"ANALYZER": "rag-" + granularity}),
			infinity.ConflictTypeIgnore,
			"",
		)
		if err != nil {
			release()
			t.Fatal(err)
		}
	}
	otherRows := make([]map[string]any, 0, 17)
	for i := 0; i < 17; i++ {
		otherRows = append(otherRows, map[string]any{
			"id":            fmt.Sprintf("otherkb-%04d", i),
			"doc_id":        "doc-1",
			"content":       "alpha beta",
			"available_int": 1,
			"pagerank_fea":  i % 3,
		})
	}
	if _, err = otherTable.Insert(otherRows); err != nil {
		release()
		t.Fatal(err)
	}

	// >8192 rows to span multiple Infinity segments and verify partial count(*) summing.
	const largeTotal = 9005
	for start := 0; start < largeTotal; start += 1000 {
		end := min(start+1000, largeTotal)
		batch := make([]map[string]any, 0, end-start)
		for i := start; i < end; i++ {
			batch = append(batch, map[string]any{
				"id":            fmt.Sprintf("large-%05d", i),
				"doc_id":        "large",
				"content":       "largekeyword",
				"available_int": 1,
			})
		}
		if _, err = table.Insert(batch); err != nil {
			release()
			t.Fatal(err)
		}
	}
	release()

	t.Run("keyword list paginates past 100 with stable order", func(t *testing.T) {
		runPage := func(offset, limit int) (*types.SearchResult, error) {
			return eng.Search(ctx, &types.SearchRequest{
				IndexNames:   []string{index},
				KbIDs:        []string{dataset},
				Offset:       offset,
				Limit:        limit,
				SelectFields: []string{"id", "content_with_weight"},
				Filter: map[string]interface{}{
					"doc_id":        "doc-1",
					"available_int": 1,
					"must_not":      map[string]interface{}{"exists": "compile_kwd"},
				},
				MatchExprs: []interface{}{
					&types.MatchTextExpr{
						Fields:       []string{"content_ltks"},
						MatchingText: "alpha beta",
						TopN:         100,
						ExtraOptions: map[string]interface{}{"minimum_should_match": 1.0},
					},
				},
				KeywordList: true,
			})
		}

		ref, err := runPage(0, 500)
		if err != nil {
			t.Fatalf("reference search failed: %v", err)
		}
		if ref.Total != totalMatching || len(ref.Chunks) != totalMatching {
			t.Fatalf("reference total=%d len=%d, want %d", ref.Total, len(ref.Chunks), totalMatching)
		}
		refIDs := make([]string, len(ref.Chunks))
		for i, c := range ref.Chunks {
			refIDs[i] = chunkIDString(c)
		}

		var pagedIDs []string
		for offset := 0; offset < totalMatching; offset += 35 {
			page, err := runPage(offset, 35)
			if err != nil {
				t.Fatalf("page offset=%d failed: %v", offset, err)
			}
			if page.Total != totalMatching {
				t.Fatalf("page offset=%d total=%d, want %d", offset, page.Total, totalMatching)
			}
			for _, c := range page.Chunks {
				pagedIDs = append(pagedIDs, chunkIDString(c))
			}
		}
		if !reflect.DeepEqual(pagedIDs, refIDs) {
			t.Fatalf("paged IDs differ from reference order")
		}

		emptyPage, err := runPage(totalMatching+10, 35)
		if err != nil {
			t.Fatalf("past-end page failed: %v", err)
		}
		if emptyPage.Total != totalMatching || len(emptyPage.Chunks) != 0 {
			t.Fatalf("past-end total=%d len=%d, want total=%d len=0", emptyPage.Total, len(emptyPage.Chunks), totalMatching)
		}
	})

	t.Run("unfiltered list breaks identical sort keys by id asc", func(t *testing.T) {
		var pagedIDs []string
		for offset := 0; offset < totalMatching; offset += 40 {
			page, err := eng.Search(ctx, &types.SearchRequest{
				IndexNames:   []string{index},
				KbIDs:        []string{dataset},
				Offset:       offset,
				Limit:        40,
				SelectFields: []string{"id"},
				Filter: map[string]interface{}{
					"doc_id":        "doc-1",
					"available_int": 1,
				},
				OrderBy: (&types.OrderByExpr{}).
					Asc("chunk_order_int").
					Asc("page_num_int").
					Asc("top_int").
					Desc("create_timestamp_flt"),
			})
			if err != nil {
				t.Fatalf("unfiltered page offset=%d failed: %v", offset, err)
			}
			for _, c := range page.Chunks {
				pagedIDs = append(pagedIDs, chunkIDString(c))
			}
		}
		wantIDs := make([]string, totalMatching)
		for i := 0; i < totalMatching; i++ {
			wantIDs[i] = fmt.Sprintf("chunk-%04d", i)
		}
		if !reflect.DeepEqual(pagedIDs, wantIDs) {
			t.Fatalf("unfiltered paged IDs do not match id-asc order")
		}
	})

	t.Run("multiple datasets merge, sort, and page stably", func(t *testing.T) {
		const combinedTotal = totalMatching + 17
		runMulti := func(offset, limit int) (*types.SearchResult, error) {
			return eng.Search(ctx, &types.SearchRequest{
				IndexNames:   []string{index},
				KbIDs:        []string{dataset, otherDataset},
				Offset:       offset,
				Limit:        limit,
				SelectFields: []string{"id"},
				Filter:       map[string]interface{}{"doc_id": "doc-1", "available_int": 1},
				MatchExprs: []interface{}{
					&types.MatchTextExpr{
						Fields:       []string{"content_ltks"},
						MatchingText: "alpha beta",
						TopN:         100,
						ExtraOptions: map[string]interface{}{"minimum_should_match": 1.0},
					},
				},
				KeywordList: true,
			})
		}
		ref, err := runMulti(0, 500)
		if err != nil {
			t.Fatalf("multi-dataset reference failed: %v", err)
		}
		if ref.Total != combinedTotal || len(ref.Chunks) != combinedTotal {
			t.Fatalf("multi-dataset total=%d len=%d, want %d", ref.Total, len(ref.Chunks), combinedTotal)
		}
		refIDs := make([]string, len(ref.Chunks))
		for i, c := range ref.Chunks {
			refIDs[i] = chunkIDString(c)
		}
		var pagedIDs []string
		for offset := 0; offset < combinedTotal; offset += 25 {
			page, err := runMulti(offset, 25)
			if err != nil {
				t.Fatalf("multi-dataset page offset=%d failed: %v", offset, err)
			}
			if page.Total != combinedTotal {
				t.Fatalf("multi-dataset page offset=%d total=%d, want %d", offset, page.Total, combinedTotal)
			}
			for _, c := range page.Chunks {
				pagedIDs = append(pagedIDs, chunkIDString(c))
			}
		}
		if !reflect.DeepEqual(pagedIDs, refIDs) {
			t.Fatalf("multi-dataset paged IDs differ from reference order")
		}
	})

	t.Run("chinese weighted phrase query counts and pages completely", func(t *testing.T) {
		const zhTotal = 189
		query := `((温控器 OR "温控器" OR ("温控器"~2)^0.5)^1.0)`
		runZh := func(offset, limit int) (*types.SearchResult, error) {
			return eng.Search(ctx, &types.SearchRequest{
				IndexNames:   []string{index},
				KbIDs:        []string{dataset},
				Offset:       offset,
				Limit:        limit,
				SelectFields: []string{"id"},
				Filter:       map[string]interface{}{"doc_id": "chinese", "available_int": 1},
				MatchExprs: []interface{}{
					&types.MatchTextExpr{
						Fields:       []string{"content_ltks^2", "content_sm_ltks"},
						MatchingText: query,
						TopN:         100,
						ExtraOptions: map[string]interface{}{"minimum_should_match": 0.3},
					},
				},
				KeywordList: true,
			})
		}
		var pagedIDs []string
		for offset := 0; offset < zhTotal; offset += 50 {
			page, err := runZh(offset, 50)
			if err != nil {
				t.Fatalf("chinese page offset=%d failed: %v", offset, err)
			}
			if page.Total != zhTotal {
				t.Fatalf("chinese page offset=%d total=%d, want %d", offset, page.Total, zhTotal)
			}
			for _, c := range page.Chunks {
				pagedIDs = append(pagedIDs, chunkIDString(c))
			}
		}
		if len(pagedIDs) != zhTotal {
			t.Fatalf("chinese paged len=%d, want %d", len(pagedIDs), zhTotal)
		}
	})

	t.Run("segmented fulltext count sums matches past 8192", func(t *testing.T) {
		for _, offset := range []int{0, 8191, 8192, 9004, 9005} {
			page, err := eng.Search(ctx, &types.SearchRequest{
				IndexNames:   []string{index},
				KbIDs:        []string{dataset},
				Offset:       offset,
				Limit:        50,
				SelectFields: []string{"id"},
				Filter:       map[string]interface{}{"doc_id": "large", "available_int": 1},
				MatchExprs: []interface{}{
					&types.MatchTextExpr{
						Fields:       []string{"content_ltks"},
						MatchingText: "largekeyword",
						TopN:         100,
					},
				},
				KeywordList: true,
			})
			if err != nil {
				t.Fatalf("large page offset=%d failed: %v", offset, err)
			}
			if page.Total != largeTotal {
				t.Fatalf("large page offset=%d total=%d, want %d", offset, page.Total, largeTotal)
			}
			wantLen := max(0, min(50, largeTotal-offset))
			if len(page.Chunks) != wantLen {
				t.Fatalf("large page offset=%d len=%d, want %d", offset, len(page.Chunks), wantLen)
			}
		}
	})

	t.Run("non-keyword-list retrieval keeps topN candidate window", func(t *testing.T) {
		res, err := eng.Search(ctx, &types.SearchRequest{
			IndexNames:   []string{index},
			KbIDs:        []string{dataset},
			Offset:       0,
			Limit:        200,
			SelectFields: []string{"id"},
			Filter:       map[string]interface{}{"doc_id": "doc-1", "available_int": 1},
			MatchExprs: []interface{}{
				&types.MatchTextExpr{
					Fields:       []string{"content_ltks"},
					MatchingText: "alpha beta",
					TopN:         100,
					ExtraOptions: map[string]interface{}{"minimum_should_match": 1.0},
				},
			},
			KeywordList: false,
		})
		if err != nil {
			t.Fatalf("non-keyword-list search failed: %v", err)
		}
		if res.Total != 100 || len(res.Chunks) != 100 {
			t.Fatalf("non-keyword-list total=%d len=%d, want 100", res.Total, len(res.Chunks))
		}
	})
}
