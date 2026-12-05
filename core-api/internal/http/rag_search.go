package http

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/dev-gonzo/saas-bear-lore/core-api/internal/auth"
	"github.com/dev-gonzo/saas-bear-lore/core-api/internal/rbac"
)

const canonicalEmbedDim = 8

func deterministicMockVector(text string) []float64 {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(text))))
	vec := make([]float64, canonicalEmbedDim)
	var norm float64
	for i := 0; i < canonicalEmbedDim; i++ {
		v := float64(int(sum[i])-128) / 128.0
		vec[i] = v
		norm += v * v
	}
	if norm == 0 {
		vec[0] = 1
		return vec
	}
	inv := 1.0 / math.Sqrt(norm)
	for i := range vec {
		vec[i] *= inv
	}
	return vec
}

func cosineSim(a, b []float64) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}
	var dot, na, nb float64
	for i := range a {
		dot += a[i] * b[i]
		na += a[i] * a[i]
		nb += b[i] * b[i]
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb))
}

func registerRAGSearchRoutes(mux *http.ServeMux, db *sql.DB, services *auth.ServiceVerifier) {
	// UC-163: Pesquisar texto indexado (FTS/ILIKE isolado por tenant)
	mux.HandleFunc("GET /internal/search/text", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		q := strings.TrimSpace(r.URL.Query().Get("q"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) || q == "" {
			writeProblem(w, 400, problem{Title: "Invalid search query", Status: 400, Code: "SEARCH_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "SEARCH_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		rows, err := db.QueryContext(
			r.Context(),
			`SELECT id::text, source_kind, source_id::text, chunk_index, chunk_text
			 FROM platform.content_chunks
			 WHERE workspace_id = $1 AND invalidated_at IS NULL
			   AND (to_tsvector('simple', chunk_text) @@ plainto_tsquery('simple', $2) OR chunk_text ILIKE '%' || $2 || '%')
			 ORDER BY chunk_index ASC LIMIT 25`,
			workspaceID, q,
		)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var id, sk, sid, txt string
			var idx int
			if rows.Scan(&id, &sk, &sid, &idx, &txt) == nil {
				items = append(items, map[string]any{"chunkId": id, "sourceKind": sk, "sourceId": sid, "chunkIndex": idx, "chunkText": txt})
			}
		}
		writeJSON(w, 200, map[string]any{"items": items})
	})

	// UC-164: Gerar embeddings versionados (rejeita dimensão incompatível; reutiliza duplicata no mesmo tenant)
	mux.HandleFunc("POST /internal/indexing/embeddings", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			ChunkID    string    `json:"chunkId"`
			ModelName  string    `json:"modelName"`
			Dimensions int       `json:"dimensions"`
			Vector     []float64 `json:"vector"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536)).Decode(&p) != nil || !uuidPattern.MatchString(p.ChunkID) {
			writeProblem(w, 400, problem{Title: "Invalid embedding request", Status: 400, Code: "EMBEDDING_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "EMBEDDING_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		if strings.TrimSpace(p.ModelName) == "" {
			p.ModelName = "bear-lore-embed-v1"
		}
		if p.Dimensions == 0 {
			p.Dimensions = canonicalEmbedDim
		}
		if p.Dimensions != canonicalEmbedDim || (len(p.Vector) > 0 && len(p.Vector) != p.Dimensions) {
			writeProblem(w, 422, problem{Title: "Incompatible embedding dimensions", Status: 422, Code: "EMBEDDING_DIMENSION_MISMATCH", CorrelationID: correlationID(r)})
			return
		}
		var chunkText, sha string
		err := db.QueryRowContext(r.Context(), "SELECT chunk_text, content_sha256 FROM platform.content_chunks WHERE id = $1 AND workspace_id = $2 AND invalidated_at IS NULL", p.ChunkID, workspaceID).Scan(&chunkText, &sha)
		if err == sql.ErrNoRows {
			writeProblem(w, 404, problem{Title: "Chunk not found", Status: 404, Code: "CHUNK_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		var existingID string
		err = db.QueryRowContext(
			r.Context(),
			"SELECT id::text FROM platform.chunk_embeddings WHERE workspace_id = $1 AND content_sha256 = $2 AND model_name = $3 AND dimensions = $4 AND invalidated_at IS NULL LIMIT 1",
			workspaceID, sha, p.ModelName, p.Dimensions,
		).Scan(&existingID)
		if err == nil && existingID != "" {
			writeJSON(w, 201, map[string]any{"id": existingID, "chunkId": p.ChunkID, "modelName": p.ModelName, "dimensions": p.Dimensions, "reused": true})
			return
		}
		vec := p.Vector
		if len(vec) == 0 {
			vec = deterministicMockVector(chunkText)
		}
		vecJSON, _ := json.Marshal(vec)
		id := newUUID()
		_, err = db.ExecContext(
			r.Context(),
			"INSERT INTO platform.chunk_embeddings (id, workspace_id, chunk_id, model_name, dimensions, vector_json, content_sha256) VALUES ($1,$2,$3,$4,$5,$6,$7) ON CONFLICT DO NOTHING",
			id, workspaceID, p.ChunkID, p.ModelName, p.Dimensions, string(vecJSON), sha,
		)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, map[string]any{"id": id, "chunkId": p.ChunkID, "modelName": p.ModelName, "dimensions": p.Dimensions, "reused": false})
	})

	// UC-165: Pesquisar por similaridade (isolado por tenant)
	mux.HandleFunc("POST /internal/search/similarity", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			Query      string `json:"query"`
			ModelName  string `json:"modelName"`
			Dimensions int    `json:"dimensions"`
			Limit      int    `json:"limit"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&p) != nil || strings.TrimSpace(p.Query) == "" {
			writeProblem(w, 400, problem{Title: "Invalid similarity query", Status: 400, Code: "SEARCH_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "SEARCH_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		if p.Dimensions == 0 {
			p.Dimensions = canonicalEmbedDim
		}
		if p.Dimensions != canonicalEmbedDim {
			writeProblem(w, 422, problem{Title: "Incompatible embedding dimensions", Status: 422, Code: "EMBEDDING_DIMENSION_MISMATCH", CorrelationID: correlationID(r)})
			return
		}
		if p.Limit <= 0 || p.Limit > 50 {
			p.Limit = 10
		}
		qVec := deterministicMockVector(p.Query)
		rows, err := db.QueryContext(
			r.Context(),
			`SELECT e.chunk_id::text, c.source_kind, c.source_id::text, c.chunk_text, e.vector_json
			 FROM platform.chunk_embeddings e
			 JOIN platform.content_chunks c ON c.id = e.chunk_id
			 WHERE e.workspace_id = $1 AND e.invalidated_at IS NULL AND c.invalidated_at IS NULL AND e.dimensions = $2`,
			workspaceID, p.Dimensions,
		)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		defer rows.Close()
		type scored struct {
			item  map[string]any
			score float64
		}
		matches := make([]scored, 0)
		for rows.Next() {
			var cid, sk, sid, txt string
			var vecRaw []byte
			if rows.Scan(&cid, &sk, &sid, &txt, &vecRaw) == nil {
				var vec []float64
				if json.Unmarshal(vecRaw, &vec) == nil {
					sc := cosineSim(qVec, vec)
					matches = append(matches, scored{
						score: sc,
						item:  map[string]any{"chunkId": cid, "sourceKind": sk, "sourceId": sid, "chunkText": txt, "score": sc},
					})
				}
			}
		}
		sort.Slice(matches, func(i, j int) bool { return matches[i].score > matches[j].score })
		if len(matches) > p.Limit {
			matches = matches[:p.Limit]
		}
		items := make([]map[string]any, 0, len(matches))
		for _, m := range matches {
			items = append(items, m.item)
		}
		writeJSON(w, 200, map[string]any{"items": items})
	})

	// UC-166: Pesquisar atributos estruturados (distingue certeza)
	mux.HandleFunc("GET /internal/search/structured", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "SEARCH_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "SEARCH_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		stateKey := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("stateKey")))
		stateValue := strings.TrimSpace(r.URL.Query().Get("stateValue"))
		certainty := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("certainty")))
		query := "SELECT id::text, entity_id::text, state_key, state_value, certainty, narrative_position FROM platform.character_states WHERE workspace_id = $1"
		args := []any{workspaceID}
		if stateKey != "" {
			args = append(args, stateKey)
			query += " AND state_key = $" + strconv.Itoa(len(args))
		}
		if stateValue != "" {
			args = append(args, stateValue)
			query += " AND upper(state_value) = upper($" + strconv.Itoa(len(args)) + ")"
		}
		if certainty != "" {
			args = append(args, certainty)
			query += " AND certainty = $" + strconv.Itoa(len(args))
		}
		rows, err := db.QueryContext(r.Context(), query+" ORDER BY created_at DESC", args...)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var id, eid, sk, sv, cert string
			var narPos sql.NullInt64
			if rows.Scan(&id, &eid, &sk, &sv, &cert, &narPos) == nil {
				item := map[string]any{"id": id, "entityId": eid, "stateKey": sk, "stateValue": sv, "certainty": cert}
				if narPos.Valid {
					item["narrativePosition"] = narPos.Int64
				}
				items = append(items, item)
			}
		}
		writeJSON(w, 200, map[string]any{"items": items})
	})

	// UC-167: Pesquisar relações (travessia BFS sem ciclo infinito e sem nós restritos)
	mux.HandleFunc("GET /internal/search/relations", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		startID := strings.TrimSpace(r.URL.Query().Get("entityId"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(startID) {
			writeProblem(w, 400, problem{Title: "Invalid entityId", Status: 400, Code: "SEARCH_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "SEARCH_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		maxDepth := 2
		if d, err := strconv.Atoi(r.URL.Query().Get("maxDepth")); err == nil && d > 0 && d <= 5 {
			maxDepth = d
		}
		var exists bool
		_ = db.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1 FROM platform.entities WHERE id = $1 AND workspace_id = $2 AND archived_at IS NULL)", startID, workspaceID).Scan(&exists)
		if !exists {
			writeProblem(w, 404, problem{Title: "Entity not found", Status: 404, Code: "ENTITY_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		rows, err := db.QueryContext(
			r.Context(),
			`SELECT r.id::text, r.from_entity_id::text, r.to_entity_id::text, rt.code
			 FROM platform.relationships r
			 JOIN platform.relationship_types rt ON rt.id = r.type_id
			 JOIN platform.entities ef ON ef.id = r.from_entity_id AND ef.workspace_id = $1 AND ef.archived_at IS NULL
			 JOIN platform.entities et ON et.id = r.to_entity_id AND et.workspace_id = $1 AND et.archived_at IS NULL
			 WHERE r.workspace_id = $1 AND r.revoked_at IS NULL`,
			workspaceID,
		)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		defer rows.Close()
		type edge struct {
			id, from, to, code string
		}
		adj := map[string][]edge{}
		for rows.Next() {
			var e edge
			if rows.Scan(&e.id, &e.from, &e.to, &e.code) == nil {
				adj[e.from] = append(adj[e.from], e)
				adj[e.to] = append(adj[e.to], edge{id: e.id, from: e.to, to: e.from, code: e.code})
			}
		}
		visited := map[string]bool{startID: true}
		type qItem struct {
			id    string
			depth int
		}
		queue := []qItem{{id: startID, depth: 0}}
		edgesOut := make([]map[string]any, 0)
		seenEdge := map[string]bool{}
		for len(queue) > 0 {
			cur := queue[0]
			queue = queue[1:]
			if cur.depth >= maxDepth {
				continue
			}
			for _, e := range adj[cur.id] {
				if !seenEdge[e.id] {
					seenEdge[e.id] = true
					edgesOut = append(edgesOut, map[string]any{"relationshipId": e.id, "fromEntityId": e.from, "toEntityId": e.to, "typeCode": e.code, "depth": cur.depth + 1})
				}
				if !visited[e.to] {
					visited[e.to] = true
					queue = append(queue, qItem{id: e.to, depth: cur.depth + 1})
				}
			}
		}
		visitedIDs := make([]string, 0, len(visited))
		for k := range visited {
			visitedIDs = append(visitedIDs, k)
		}
		writeJSON(w, 200, map[string]any{"entityId": startID, "maxDepth": maxDepth, "visitedIds": visitedIDs, "edges": edgesOut})
	})

	// UC-168: Combinar resultados de busca (deduplicação e filtros de tenant em todos os ramos)
	mux.HandleFunc("POST /internal/search/hybrid", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			Query string `json:"query"`
			Limit int    `json:"limit"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&p) != nil || strings.TrimSpace(p.Query) == "" {
			writeProblem(w, 400, problem{Title: "Invalid hybrid search", Status: 400, Code: "SEARCH_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "SEARCH_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		if p.Limit <= 0 || p.Limit > 50 {
			p.Limit = 10
		}
		dedup := map[string]map[string]any{}
		// Branch 1: FTS
		fRows, err := db.QueryContext(
			r.Context(),
			`SELECT id::text, source_kind, source_id::text, chunk_text
			 FROM platform.content_chunks
			 WHERE workspace_id = $1 AND invalidated_at IS NULL AND chunk_text ILIKE '%' || $2 || '%' LIMIT 25`,
			workspaceID, strings.TrimSpace(p.Query),
		)
		if err == nil {
			for fRows.Next() {
				var cid, sk, sid, txt string
				if fRows.Scan(&cid, &sk, &sid, &txt) == nil {
					dedup[cid] = map[string]any{"chunkId": cid, "sourceKind": sk, "sourceId": sid, "chunkText": txt, "branches": []string{"FTS"}}
				}
			}
			fRows.Close()
		}
		// Branch 2: Similarity
		qVec := deterministicMockVector(p.Query)
		sRows, err := db.QueryContext(
			r.Context(),
			`SELECT e.chunk_id::text, c.source_kind, c.source_id::text, c.chunk_text, e.vector_json
			 FROM platform.chunk_embeddings e
			 JOIN platform.content_chunks c ON c.id = e.chunk_id
			 WHERE e.workspace_id = $1 AND e.invalidated_at IS NULL AND c.invalidated_at IS NULL`,
			workspaceID,
		)
		if err == nil {
			for sRows.Next() {
				var cid, sk, sid, txt string
				var vecRaw []byte
				if sRows.Scan(&cid, &sk, &sid, &txt, &vecRaw) == nil {
					var vec []float64
					if json.Unmarshal(vecRaw, &vec) == nil && cosineSim(qVec, vec) > -1 {
						if existing, ok := dedup[cid]; ok {
							existing["branches"] = []string{"FTS", "SIMILARITY"}
						} else {
							dedup[cid] = map[string]any{"chunkId": cid, "sourceKind": sk, "sourceId": sid, "chunkText": txt, "branches": []string{"SIMILARITY"}}
						}
					}
				}
			}
			sRows.Close()
		}
		items := make([]map[string]any, 0, len(dedup))
		for _, v := range dedup {
			items = append(items, v)
			if len(items) >= p.Limit {
				break
			}
		}
		writeJSON(w, 200, map[string]any{"items": items})
	})

	// UC-169: Invalidar índices obsoletos (não apaga cânone validado)
	mux.HandleFunc("POST /internal/indexing/invalidate", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			SourceKind string `json:"sourceKind"`
			SourceID   string `json:"sourceId"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p) != nil || !uuidPattern.MatchString(p.SourceID) {
			writeProblem(w, 400, problem{Title: "Invalid invalidate request", Status: 400, Code: "INDEX_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "INDEX_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		res, _ := db.ExecContext(
			r.Context(),
			"UPDATE platform.content_chunks SET invalidated_at = now() WHERE workspace_id = $1 AND source_kind = $2 AND source_id = $3 AND invalidated_at IS NULL",
			workspaceID, strings.ToUpper(strings.TrimSpace(p.SourceKind)), p.SourceID,
		)
		_, _ = db.ExecContext(
			r.Context(),
			"UPDATE platform.chunk_embeddings SET invalidated_at = now() WHERE workspace_id = $1 AND chunk_id IN (SELECT id FROM platform.content_chunks WHERE workspace_id = $1 AND source_kind = $2 AND source_id = $3) AND invalidated_at IS NULL",
			workspaceID, strings.ToUpper(strings.TrimSpace(p.SourceKind)), p.SourceID,
		)
		affected, _ := res.RowsAffected()
		writeJSON(w, 200, map[string]any{"invalidatedChunks": affected, "canonPreserved": true})
	})

	// UC-170: Reindexar revisão alterada (cena inalterada não consome nova chamada de embedding)
	mux.HandleFunc("POST /internal/indexing/reindex", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			SourceKind string `json:"sourceKind"`
			SourceID   string `json:"sourceId"`
			Text       string `json:"text"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 262144)).Decode(&p) != nil || !uuidPattern.MatchString(p.SourceID) || strings.TrimSpace(p.Text) == "" {
			writeProblem(w, 400, problem{Title: "Invalid reindex request", Status: 400, Code: "INDEX_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "INDEX_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		sk := strings.ToUpper(strings.TrimSpace(p.SourceKind))
		txt := strings.TrimSpace(p.Text)
		sum := sha256.Sum256([]byte(txt))
		shaHex := hex.EncodeToString(sum[:])

		var activeCount int
		_ = db.QueryRowContext(r.Context(), "SELECT count(*) FROM platform.content_chunks WHERE workspace_id = $1 AND source_kind = $2 AND source_id = $3 AND content_sha256 = $4 AND invalidated_at IS NULL", workspaceID, sk, p.SourceID, shaHex).Scan(&activeCount)
		if activeCount > 0 {
			writeJSON(w, 200, map[string]any{"reindexed": false, "skippedUnchanged": true, "embeddingCalls": 0, "contentSha256": shaHex})
			return
		}
		_, _ = db.ExecContext(r.Context(), "UPDATE platform.content_chunks SET invalidated_at = now() WHERE workspace_id = $1 AND source_kind = $2 AND source_id = $3 AND invalidated_at IS NULL", workspaceID, sk, p.SourceID)
		chunkID := newUUID()
		_, _ = db.ExecContext(r.Context(), "INSERT INTO platform.content_chunks (id, workspace_id, source_kind, source_id, content_sha256, chunk_index, chunk_text) VALUES ($1,$2,$3,$4,$5,0,$6)", chunkID, workspaceID, sk, p.SourceID, shaHex, txt)
		vecJSON, _ := json.Marshal(deterministicMockVector(txt))
		_, _ = db.ExecContext(r.Context(), "INSERT INTO platform.chunk_embeddings (id, workspace_id, chunk_id, model_name, dimensions, vector_json, content_sha256) VALUES ($1,$2,$3,'bear-lore-embed-v1',$4,$5,$6)", newUUID(), workspaceID, chunkID, canonicalEmbedDim, string(vecJSON), shaHex)
		writeJSON(w, 200, map[string]any{"reindexed": true, "skippedUnchanged": false, "embeddingCalls": 1, "contentSha256": shaHex})
	})

	// UC-171: Montar contexto autorizado (exclui obra restrita e conhecimento futuro)
	mux.HandleFunc("POST /internal/context/build", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			Query               string `json:"query"`
			WorkID              string `json:"workId"`
			AtNarrativePosition *int   `json:"atNarrativePosition"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid context build request", Status: 400, Code: "CONTEXT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "CONTEXT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		if strings.TrimSpace(p.WorkID) != "" {
			if !uuidPattern.MatchString(p.WorkID) || !authorizeScope(r.Context(), db, workspaceID, subject, role, "WORK", p.WorkID, false) {
				writeProblem(w, 403, problem{Title: "Work not authorized", Status: 403, Code: "SCOPE_FORBIDDEN", CorrelationID: correlationID(r)})
				return
			}
		}
		kQuery := "SELECT id::text, topic, fact_summary, learned_at_position FROM platform.character_knowledge WHERE workspace_id = $1"
		kArgs := []any{workspaceID}
		if p.AtNarrativePosition != nil {
			kArgs = append(kArgs, *p.AtNarrativePosition)
			kQuery += " AND learned_at_position <= $" + strconv.Itoa(len(kArgs))
		}
		kRows, err := db.QueryContext(r.Context(), kQuery+" ORDER BY learned_at_position ASC", kArgs...)
		knowledge := make([]map[string]any, 0)
		if err == nil {
			for kRows.Next() {
				var id, topic, summary string
				var pos int
				if kRows.Scan(&id, &topic, &summary, &pos) == nil {
					knowledge = append(knowledge, map[string]any{"id": id, "topic": topic, "factSummary": summary, "learnedAtPosition": pos, "createdAt": time.Now().UTC().Format(time.RFC3339)})
				}
			}
			kRows.Close()
		}
		writeJSON(w, 200, map[string]any{"workId": p.WorkID, "atNarrativePosition": p.AtNarrativePosition, "knowledge": knowledge})
	})
}
