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
	"fmt"
	"slices"
	"sort"
	"strings"

	"ragflow/internal/common"
	"ragflow/internal/engine/types"
)

const (
	keywordListScoreColumn = "_keyword_list_score"
	keywordListCountColumn = "_keyword_list_count"
)

// withIDTieBreaker returns an OrderByExpr with an ascending "id" tie-breaker
// appended when includeID is true and "id" is not already present. Infinity
// does not guarantee deterministic cross-page ordering among rows sharing
// identical sort keys unless a unique tie-breaker is specified.
func withIDTieBreaker(orderBy *types.OrderByExpr, includeID bool) *types.OrderByExpr {
	if orderBy == nil || len(orderBy.Fields) == 0 || !includeID {
		return orderBy
	}
	for _, field := range orderBy.Fields {
		if field.Field == "id" {
			return orderBy
		}
	}
	fields := make([]types.OrderByField, len(orderBy.Fields)+1)
	copy(fields, orderBy.Fields)
	fields[len(orderBy.Fields)] = types.OrderByField{Field: "id", Type: types.SortAsc}
	return &types.OrderByExpr{Fields: fields}
}

// totalSearchTableCount computes how many Infinity tables a SearchRequest spans.
func totalSearchTableCount(indexNames, kbIDs []string) int {
	total := 0
	for _, indexName := range indexNames {
		if strings.HasPrefix(indexName, "ragflow_doc_meta_") {
			total++
		} else if len(kbIDs) == 0 {
			total++
		} else {
			total += len(kbIDs)
		}
	}
	return total
}

// keywordListScoreExpr returns the exact Infinity expression used for sorting
// and projecting keyword-list hits so DB-side sorting and post-merge ordering
// share one identical score representation.
func keywordListScoreExpr(isSkillIndex, isMemoryIndex bool) string {
	if !isSkillIndex && !isMemoryIndex {
		return fmt.Sprintf("score() + %s", common.PAGERANK_FLD)
	}
	return "score()"
}

// buildKeywordListCountPredicate builds the full-text filter predicate used to
// count all matching rows without top-N truncation.
func buildKeywordListCountPredicate(fields, matchingText, minMatchPercent, filterStr string) string {
	safeFields := strings.ReplaceAll(fields, "'", "''")
	safeText := strings.ReplaceAll(matchingText, "'", "''")
	predicate := fmt.Sprintf("filter_fulltext('%s', '%s', 'minimum_should_match=%s')", safeFields, safeText, minMatchPercent)
	if filterStr != "" {
		return fmt.Sprintf("(%s) AND %s", filterStr, predicate)
	}
	return predicate
}

// sumInfinityCountColumn sums all partial count rows returned by Infinity for a
// count(*) query. Full-text queries can emit one partial count per segment.
func sumInfinityCountColumn(columnData map[string][]interface{}, preferredColumn string) int64 {
	values, ok := columnData[preferredColumn]
	if !ok {
		for _, col := range columnData {
			values = col
			break
		}
	}
	var total int64
	for _, v := range values {
		total += coerceToInt64(v)
	}
	return total
}

func coerceToInt64(v interface{}) int64 {
	switch n := v.(type) {
	case int:
		return int64(n)
	case int8:
		return int64(n)
	case int16:
		return int64(n)
	case int32:
		return int64(n)
	case int64:
		return n
	case uint:
		return int64(n)
	case uint8:
		return int64(n)
	case uint16:
		return int64(n)
	case uint32:
		return int64(n)
	case uint64:
		return int64(n)
	case float32:
		return int64(n)
	case float64:
		return int64(n)
	default:
		if i, ok := common.GetInt(v); ok {
			return int64(i)
		}
		return 0
	}
}

// applyKeywordListOrdering reuses the database's exact score expression, orders
// ties deterministically by id ascending, and slices the requested page window.
func applyKeywordListOrdering(chunks []map[string]interface{}, scoreColumn string, offset, pageSize int, multipleTables bool) []map[string]interface{} {
	for i := range chunks {
		if raw, ok := chunks[i][keywordListScoreColumn]; ok {
			if f, ok := common.ToFloat(raw); ok {
				chunks[i]["_score"] = f
			}
			delete(chunks[i], keywordListScoreColumn)
		} else if scoreColumn != "" {
			if raw, ok := chunks[i][scoreColumn]; ok {
				if f, ok := common.ToFloat(raw); ok {
					chunks[i]["_score"] = f
				}
			}
		}
	}

	sort.SliceStable(chunks, func(i, j int) bool {
		scoreI := getChunkScore(chunks[i])
		scoreJ := getChunkScore(chunks[j])
		if scoreI != scoreJ {
			return scoreI > scoreJ
		}
		return chunkIDString(chunks[i]) < chunkIDString(chunks[j])
	})

	if multipleTables {
		if offset > 0 {
			if offset >= len(chunks) {
				return chunks[:0]
			}
			chunks = chunks[offset:]
		}
	}
	if pageSize > 0 && len(chunks) > pageSize {
		chunks = chunks[:pageSize]
	}
	return chunks
}

func chunkIDString(chunk map[string]interface{}) string {
	if v, ok := chunk["id"]; ok && v != nil {
		if s, ok := v.(string); ok {
			return s
		}
		return fmt.Sprint(v)
	}
	return ""
}

// ensureColumnPresent appends column to columns when not already present.
func ensureColumnPresent(columns []string, column string) []string {
	if slices.Contains(columns, column) {
		return columns
	}
	return append(columns, column)
}
