package http

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
)

func validContextChunkType(value string) bool {
	switch value {
	case "CHAPTER", "PARAGRAPH", "EVENT", "CHARACTER", "OBJECT", "LOCATION":
		return true
	default:
		return false
	}
}

func stringSlice(value any) []string {
	out := make([]string, 0)
	switch items := value.(type) {
	case []string:
		for _, item := range items {
			if item = strings.TrimSpace(item); item != "" {
				out = append(out, item)
			}
		}
	case []any:
		for _, item := range items {
			if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
	}
	return out
}

func intSlice(value any) []int {
	out := make([]int, 0)
	switch items := value.(type) {
	case []int:
		return items
	case []any:
		for _, item := range items {
			if number, ok := item.(float64); ok && number >= 0 {
				out = append(out, int(number))
			}
		}
	}
	return out
}

func paragraphOffset(text string, paragraphIndex int) int {
	if paragraphIndex < 0 {
		return -1
	}
	paragraphs := strings.FieldsFunc(text, func(r rune) bool { return r == '\n' })
	cursor, index := 0, 0
	for _, paragraph := range paragraphs {
		paragraph = strings.TrimSpace(paragraph)
		if paragraph == "" {
			continue
		}
		offset := strings.Index(text[cursor:], paragraph)
		if offset < 0 {
			continue
		}
		cursor += offset
		if index == paragraphIndex {
			return cursor
		}
		cursor += len(paragraph)
		index++
	}
	return -1
}

func mapList(value any) []map[string]any {
	out := make([]map[string]any, 0)
	switch items := value.(type) {
	case []map[string]any:
		return items
	case []any:
		for _, item := range items {
			if m, ok := item.(map[string]any); ok {
				out = append(out, m)
			}
		}
	}
	return out
}

func eventParticipantRole(event map[string]any, name string) string {
	for _, item := range mapList(event["participantRoles"]) {
		if strings.EqualFold(strings.TrimSpace(stringValue(item["name"])), strings.TrimSpace(name)) {
			role := strings.ToUpper(strings.TrimSpace(stringValue(item["role"])))
			switch role {
			case "ACTOR", "TARGET", "LOCATION", "OBJECT", "PARTICIPANT":
				return role
			}
		}
	}
	return "PARTICIPANT"
}

func stringValue(value any) string {
	if value == nil {
		return ""
	}
	if s, ok := value.(string); ok {
		return s
	}
	return ""
}

func resolveContextualizedEntities(ctx context.Context, tx *sql.Tx, workspaceID, workID, subject string, entities []map[string]any) error {
	defaults := map[string]string{
		"PERSONAGEM":  "personagens",
		"PESSOA_REAL": "pessoas_reais",
		"LUGAR":       "lugares",
		"CRIATURA":    "criaturas",
		"OBJETO":      "objetos",
		"ORGANIZACAO": "organizacoes",
		"CONCEITO":    "conceitos",
		"OUTRO":       "outros",
	}
	for _, slug := range defaults {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO platform.catalogs (id,workspace_id,scope_type,scope_id,slug,name,description,is_system)
			 VALUES ($1,$2,'WORKSPACE',$2,$3,$4,$5,true) ON CONFLICT DO NOTHING`,
			newUUID(), workspaceID, slug, catalogLabel(slug), "Entidades narrativas descobertas no manuscrito",
		); err != nil {
			return err
		}
	}

	for _, entity := range entities {
		name := strings.TrimSpace(stringValue(entity["name"]))
		kind := strings.ToUpper(strings.TrimSpace(stringValue(entity["kind"])))
		slug, ok := defaults[kind]
		if !ok || name == "" {
			continue
		}
		var catalogID string
		if err := tx.QueryRowContext(ctx, `SELECT id::text FROM platform.catalogs WHERE workspace_id=$1 AND scope_type='WORKSPACE' AND scope_id=$1 AND slug=$2`, workspaceID, slug).Scan(&catalogID); err != nil {
			return err
		}

		candidates := map[string]struct{}{}
		rows, err := tx.QueryContext(ctx, `
			SELECT DISTINCT e.id::text
			FROM platform.entities e
			LEFT JOIN platform.entity_aliases a ON a.workspace_id=e.workspace_id AND a.entity_id=e.id
			WHERE e.workspace_id=$1 AND e.catalog_id=$2 AND e.scope_type='WORK' AND e.scope_id=$3 AND e.archived_at IS NULL
			  AND (lower(e.name)=lower($4) OR lower(a.alias_text)=lower($4))`, workspaceID, catalogID, workID, name)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id string
			if rows.Scan(&id) == nil {
				candidates[id] = struct{}{}
			}
		}
		rows.Close()
		entityID := ""
		if len(candidates) == 1 {
			for id := range candidates {
				entityID = id
			}
		} else {
			entityID = newUUID()
			if _, err := tx.ExecContext(ctx, `INSERT INTO platform.entities (id,workspace_id,catalog_id,scope_type,scope_id,name,summary) VALUES ($1,$2,$3,'WORK',$4,$5,$6)`, entityID, workspaceID, catalogID, workID, name, "Identidade narrativa extraída; revisar nomes e aliases sugeridos."); err != nil {
				return err
			}
		}
		entity["entityId"] = entityID

		for _, alias := range stringSlice(entity["aliases"]) {
			if strings.EqualFold(alias, name) {
				continue
			}
			var aliasOwnerCount int
			if err := tx.QueryRowContext(ctx, `
				SELECT count(DISTINCT e.id)
				FROM platform.entity_aliases a JOIN platform.entities e ON e.id=a.entity_id AND e.workspace_id=a.workspace_id
				WHERE a.workspace_id=$1 AND e.scope_type='WORK' AND e.scope_id=$2 AND e.archived_at IS NULL AND lower(a.alias_text)=lower($3)`,
				workspaceID, workID, alias,
			).Scan(&aliasOwnerCount); err != nil {
				return err
			}
			var currentOwner bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM platform.entity_aliases WHERE workspace_id=$1 AND entity_id=$2 AND lower(alias_text)=lower($3))`, workspaceID, entityID, alias).Scan(&currentOwner); err != nil {
				return err
			}
			if aliasOwnerCount == 0 && !currentOwner {
				if _, err := tx.ExecContext(ctx, `INSERT INTO platform.entity_aliases (id,workspace_id,entity_id,alias_text,context_note,created_by)
					VALUES ($1,$2,$3,$4,'Sugestão automática de contextualização; confirmar antes de reutilizar.', $5)`, newUUID(), workspaceID, entityID, alias, subject); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func catalogLabel(slug string) string {
	switch slug {
	case "personagens":
		return "Personagens"
	case "lugares":
		return "Lugares"
	case "objetos":
		return "Objetos"
	case "organizacoes":
		return "Organizações"
	default:
		return slug
	}
}

func latestContextualizationRevision(ctx context.Context, tx *sql.Tx, workspaceID, sectionID string) (int, string, string) {
	var revisionNumber int
	var manuscriptID, plainText string
	err := tx.QueryRowContext(ctx, `SELECT revision_number, manuscript_id::text, plain_text FROM platform.manuscript_revisions WHERE workspace_id=$1 AND section_id=$2 ORDER BY revision_number DESC LIMIT 1`, workspaceID, sectionID).Scan(&revisionNumber, &manuscriptID, &plainText)
	if err != nil {
		return 0, "", ""
	}
	return revisionNumber, manuscriptID, plainText
}

func refreshContextualizedEntities(ctx context.Context, db *sql.DB, workspaceID, workID string, raw []byte) (json.RawMessage, int) {
	var stored []map[string]any
	if json.Unmarshal(raw, &stored) != nil {
		return json.RawMessage(raw), 0
	}
	rows, err := db.QueryContext(ctx, `SELECT e.id::text,e.name,coalesce(json_agg(a.alias_text) FILTER (WHERE a.id IS NOT NULL),'[]'::json)
		FROM platform.entities e
		LEFT JOIN platform.entity_aliases a ON a.workspace_id=e.workspace_id AND a.entity_id=e.id
		WHERE e.workspace_id=$1 AND e.scope_type='WORK' AND e.scope_id=$2 AND e.archived_at IS NULL
		GROUP BY e.id,e.name`, workspaceID, workID)
	if err != nil {
		return json.RawMessage(raw), len(stored)
	}
	defer rows.Close()
	type activeEntity struct {
		name    string
		aliases []string
	}
	active := make(map[string]activeEntity)
	for rows.Next() {
		var id, name string
		var aliasesRaw []byte
		if rows.Scan(&id, &name, &aliasesRaw) == nil {
			var aliases []string
			_ = json.Unmarshal(aliasesRaw, &aliases)
			active[id] = activeEntity{name: name, aliases: aliases}
		}
	}
	refreshed := make([]map[string]any, 0, len(stored))
	for _, item := range stored {
		id := strings.TrimSpace(stringValue(item["entityId"]))
		if id == "" {
			refreshed = append(refreshed, item)
			continue
		}
		entity, ok := active[id]
		if !ok {
			continue
		}
		item["name"] = entity.name
		item["aliases"] = entity.aliases
		refreshed = append(refreshed, item)
	}
	encoded, err := json.Marshal(refreshed)
	if err != nil {
		return json.RawMessage(raw), len(stored)
	}
	return json.RawMessage(encoded), len(refreshed)
}
