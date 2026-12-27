package huahua

// HC-20 · 旧版画布数据迁移（二）：把旧库里的画布、短剧项目、素材写进新库。
//
// 规则：
//   - 先拷文件，再用一个数据库事务写入全部记录；任何一步失败，事务回滚、本次新建的文件删除，新数据保持原样。
//   - 只新增，不更新、不删除新库已有的记录：ID 已存在就跳过；名称类唯一约束冲突时改名或并入同名项。
//   - 每条处理过的旧记录都写进 huahua_legacy_items，重复执行只补缺的；用户在新画布删掉的内容不会又被迁回来。
//   - 列按“新旧两边都有”取交集，新增的列填零值，所以不依赖旧库的具体版本。
//   - 旧版是单用户桌面程序，旧库里所有本机用户的内容都归到执行迁移的花花账号名下。
//
// 不迁移：模型渠道与密钥、账号、积分、画布助手的运行记录（格式随版本变化），以及旧版存在浏览器里的临时会话。

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"yingce/backend/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

// LegacyMigration 记录某个花花账号对某个旧数据目录的处理结果。
type LegacyMigration struct {
	SourceID   string `gorm:"primaryKey;size:32"`
	UserID     string `gorm:"primaryKey;size:36"`
	Path       string `gorm:"type:text"`
	Status     string `gorm:"size:16"` // done | dismissed
	ReportJSON string `gorm:"type:text"`
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

func (LegacyMigration) TableName() string { return "huahua_legacy_migrations" }

// LegacyItem 是已处理旧记录的台账。NewID 为空表示跳过（新库已有同 ID 或同名内容）。
type LegacyItem struct {
	SourceID string `gorm:"primaryKey;size:32"`
	Table    string `gorm:"primaryKey;size:64;column:table_name"`
	OldID    string `gorm:"primaryKey;size:160"`
	NewID    string `gorm:"size:160"`
}

func (LegacyItem) TableName() string { return "huahua_legacy_items" }

const (
	legacyStatusDone      = "done"
	legacyStatusDismissed = "dismissed"
)

type legacyRow map[string]any

func (r legacyRow) str(column string) string {
	switch v := r[column].(type) {
	case string:
		return v
	case []byte:
		return string(v)
	case nil:
		return ""
	default:
		return fmt.Sprint(v)
	}
}

type legacyConflict int

const (
	conflictSkip   legacyConflict = iota // 保留新库的，丢弃旧记录
	conflictMerge                        // 指向新库已有的同名项
	conflictRename                       // 改名后作为新记录写入
)

type legacyTable struct {
	model    any
	owner    string            // 所属用户列；值必须是旧库的用户
	parent   string            // 父记录列；父记录必须是本次（或以前）迁移过来的
	parentOf string            // 父表名
	refs     map[string]string // 必须在新库存在的外键列 → 表名；不存在就丢弃这行
	key      []string          // 台账主键列，默认 id
	conflict legacyConflict
	rename   []string // conflictRename / 唯一名：要改的列
	label    string   // 报告里的中文名，空则不单列
	prepare  func(im *legacyImport, row legacyRow) bool
}

// legacyTables 按依赖顺序排列：被引用的表在前。
var legacyTables = []legacyTable{
	{model: &model.AssetFolder{}, owner: "user_id", conflict: conflictMerge, label: "素材文件夹"},
	{model: &model.StyleProfile{}, owner: "user_id", label: "风格"},
	{model: &model.Resource{}, owner: "user_id", label: "素材文件", prepare: prepareLegacyResource},
	{model: &model.VoiceProfile{}, owner: "user_id", conflict: conflictMerge, label: "音色"},
	{model: &model.Task{}, owner: "user_id", label: "创作记录", prepare: prepareLegacyTask},
	{model: &model.Result{}, owner: "user_id", parent: "task_id", parentOf: "tasks"},
	{model: &model.Project{}, owner: "user_id", conflict: conflictRename, rename: []string{"name"}, label: "短剧项目"},
	{model: &model.ProjectUnit{}, parent: "project_id", parentOf: "projects", label: "章节与剧集"},
	{model: &model.CanvasProject{}, owner: "user_id", label: "画布"},
	{model: &model.CanvasUnitLink{}, parent: "canvas_id", parentOf: "canvas_projects"},
	{model: &model.Asset{}, owner: "user_id", label: "素材"},
	{model: &model.AssetVersion{}, parent: "asset_id", parentOf: "assets"},
	{model: &model.AssetRepresentation{}, parent: "asset_version_id", parentOf: "asset_versions"},
	{model: &model.CharacterVoiceBinding{}, parent: "asset_version_id", parentOf: "asset_versions"},
	{model: &model.ProjectAssetFolder{}, parent: "project_id", parentOf: "projects", conflict: conflictMerge},
	{model: &model.ProjectAssetLink{}, parent: "project_id", parentOf: "projects"},
	{model: &model.ProjectAssetCandidate{}, parent: "project_id", parentOf: "projects"},
	{model: &model.Shot{}, parent: "project_id", parentOf: "projects", label: "分镜"},
	{model: &model.ShotRevision{}, parent: "shot_id", parentOf: "shots"},
	{model: &model.ShotArtifact{}, parent: "shot_id", parentOf: "shots"},
	{model: &model.ShotAssetReference{}, parent: "shot_id", parentOf: "shots"},
	{model: &model.CanvasSnapshot{}, parent: "canvas_id", parentOf: "canvas_projects"},
	{model: &model.CanvasSnapshotResource{}, parent: "snapshot_id", parentOf: "canvas_snapshots", refs: map[string]string{"resource_id": "resources"}, key: []string{"snapshot_id", "resource_id"}},
	{model: &model.WorkflowTemplateVersion{}, conflict: conflictMerge},
	{model: &model.WorkflowInstance{}, parent: "project_id", parentOf: "projects"},
	{model: &model.WorkflowStepInstance{}, parent: "workflow_instance_id", parentOf: "workflow_instances", prepare: prepareLegacyStep},
	{model: &model.WorkflowStepTask{}, parent: "workflow_step_id", parentOf: "workflow_step_instances"},
	{model: &model.ProductionTaskLink{}, parent: "task_id", parentOf: "tasks"},
	{model: &model.SkillLibraryCategory{}, owner: "owner_id", conflict: conflictMerge},
	{model: &model.Skill{}, owner: "owner_id", label: "技能", prepare: prepareLegacySkill},
	{model: &model.SkillVersion{}, parent: "skill_id", parentOf: "skills", prepare: prepareLegacySkillVersion},
	{model: &model.SkillFile{}, parent: "skill_version_id", parentOf: "skill_versions"},
	{model: &model.UserSkillState{}, owner: "user_id", refs: map[string]string{"skill_id": "skills"}},
}

// LegacyReport 是一次迁移的结果，前端直接展示。
type LegacyReport struct {
	Imported     map[string]int `json:"imported"` // 中文名 → 新增条数
	ImportedRows int            `json:"importedRows"`
	SkippedRows  int            `json:"skippedRows"` // 新库已有、保留新数据的条数
	Files        int            `json:"files"`
	MissingFiles int            `json:"missingFiles"` // 旧目录里已经没有的素材文件
	RemoteFiles  int            `json:"remoteFiles"`  // 存在用户自有对象存储上的素材，密钥不迁移
	FinishedAt   time.Time      `json:"finishedAt"`
}

type legacyImport struct {
	src      legacySource
	old      *gorm.DB
	oldUsers map[string]bool
	userID   string
	copier   *legacyCopier
	now      time.Time
	progress func(done, total int)

	rows    map[string][]legacyRow       // 表 → 选中的旧记录（文件已拷好、字段已处理）
	ledger  map[string]map[string]string // 表 → 旧 ID → 新 ID（空 = 跳过）
	schemas map[string]*schema.Schema
	remap   map[string]string // 并入同名项时的旧 ID → 新 ID
	report  LegacyReport
}

var legacySchemaCache sync.Map

func legacySchema(db *gorm.DB, value any) (*schema.Schema, error) {
	return schema.Parse(value, &legacySchemaCache, db.NamingStrategy)
}

func legacyOldUsers(old *gorm.DB) (map[string]bool, error) {
	var ids []string
	if err := old.Raw("SELECT id FROM users").Scan(&ids).Error; err != nil {
		return nil, err
	}
	users := map[string]bool{}
	for _, id := range ids {
		if id != "" && id != SystemActorID {
			users[id] = true
		}
	}
	return users, nil
}

func readLegacyRows(ctx context.Context, old *gorm.DB, table string) ([]legacyRow, error) {
	rows, err := old.WithContext(ctx).Raw(`SELECT * FROM "` + table + `"`).Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanLegacyRows(rows)
}

func scanLegacyRows(rows *sql.Rows) ([]legacyRow, error) {
	columns, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	var out []legacyRow
	for rows.Next() {
		values, targets := make([]any, len(columns)), make([]any, len(columns))
		for i := range values {
			targets[i] = &values[i]
		}
		if err := rows.Scan(targets...); err != nil {
			return nil, err
		}
		row := legacyRow{}
		for i, name := range columns {
			row[strings.ToLower(name)] = values[i]
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func (t legacyTable) rowKey(row legacyRow) string {
	if len(t.key) == 0 {
		return row.str("id")
	}
	parts := make([]string, len(t.key))
	for i, column := range t.key {
		parts[i] = row.str(column)
	}
	return strings.Join(parts, "|")
}

// importLegacy 执行一次迁移。db 是新库，src 只读。
func importLegacy(ctx context.Context, db *gorm.DB, dataDir string, src legacySource, old *gorm.DB, userID string, now time.Time, progress func(done, total int)) (report LegacyReport, err error) {
	im := &legacyImport{
		src: src, old: old, userID: userID, now: now, progress: progress,
		copier: &legacyCopier{src: src, dataDir: dataDir},
		rows:   map[string][]legacyRow{}, ledger: map[string]map[string]string{},
		schemas: map[string]*schema.Schema{}, remap: map[string]string{},
		report: LegacyReport{Imported: map[string]int{}},
	}
	committed := false
	defer func() {
		if !committed {
			im.copier.rollback()
		}
	}()
	if im.oldUsers, err = legacyOldUsers(old); err != nil {
		return report, fmt.Errorf("读取旧版账号失败：%w", err)
	}
	var items []LegacyItem
	if err = db.WithContext(ctx).Where("source_id = ?", src.ID).Find(&items).Error; err != nil {
		return report, err
	}
	for _, item := range items {
		im.note(item.Table, item.OldID, item.NewID)
		if item.NewID != "" && item.NewID != item.OldID {
			im.remap[item.OldID] = item.NewID
		}
	}
	if err = im.load(ctx, db); err != nil {
		return report, err
	}
	if err = im.copyFiles(ctx); err != nil {
		return report, fmt.Errorf("复制旧版素材失败：%w", err)
	}
	err = db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, table := range legacyTables {
			if err := im.writeTable(tx, table); err != nil {
				return err
			}
		}
		im.report.FinishedAt = now
		im.report.Files = len(im.copier.created)
		raw, err := json.Marshal(im.report)
		if err != nil {
			return err
		}
		return tx.Save(&LegacyMigration{SourceID: src.ID, UserID: userID, Path: src.Path, Status: legacyStatusDone, ReportJSON: string(raw), CreatedAt: now, UpdatedAt: now}).Error
	})
	if err != nil {
		return report, fmt.Errorf("写入新画布数据失败，已全部撤销：%w", err)
	}
	committed = true
	return im.report, nil
}

func (im *legacyImport) note(table, oldID, newID string) {
	if im.ledger[table] == nil {
		im.ledger[table] = map[string]string{}
	}
	im.ledger[table][oldID] = newID
}

// load 读出全部还没处理过、且属于旧版用户的记录。
func (im *legacyImport) load(ctx context.Context, db *gorm.DB) error {
	for _, table := range legacyTables {
		sch, err := legacySchema(db, table.model)
		if err != nil {
			return err
		}
		im.schemas[sch.Table] = sch
		if !im.old.Migrator().HasTable(sch.Table) {
			continue
		}
		rows, err := readLegacyRows(ctx, im.old, sch.Table)
		if err != nil {
			return fmt.Errorf("读取旧版数据表 %s 失败：%w", sch.Table, err)
		}
		// 父文件夹要先于子文件夹等同表引用：按创建时间写入即可，新库这些列没有外键。
		for _, row := range rows {
			key := table.rowKey(row)
			if strings.Trim(key, "|") == "" || len(key) > 160 {
				continue
			}
			if _, seen := im.ledger[sch.Table][key]; seen {
				continue
			}
			if table.owner != "" && !im.oldUsers[row.str(table.owner)] {
				continue
			}
			im.rows[sch.Table] = append(im.rows[sch.Table], row)
		}
	}
	return nil
}

// copyFiles 在写库之前把素材、播放副本和技能包拷好，并把最终的 key 写回记录。
func (im *legacyImport) copyFiles(ctx context.Context) error {
	resources, versions := im.rows["resources"], im.rows["skill_versions"]
	total, done := len(resources)+len(versions), 0
	step := func() error {
		done++
		if im.progress != nil {
			im.progress(done, total)
		}
		return ctx.Err()
	}
	for _, row := range resources {
		if provider := strings.ToLower(strings.TrimSpace(row.str("provider"))); provider != "" && provider != "local" {
			im.report.RemoteFiles++
		} else {
			if key := row.str("object_key"); key != "" {
				newKey, found, err := im.copier.copy("resources", key)
				if err != nil {
					return err
				}
				row["object_key"] = newKey
				if !found && row.str("status") == string(model.ResourceStatusReady) {
					im.report.MissingFiles++
					row["status"], row["error"] = string(model.ResourceStatusFailed), "旧版数据目录中已没有这个文件"
				}
			}
			row["storage_setting_id"], row["endpoint"], row["bucket"] = "", "", ""
		}
		if key := row.str("playback_object_key"); key != "" {
			newKey, found, err := im.copier.copy("playback", key)
			if err != nil {
				return err
			}
			row["playback_object_key"] = newKey
			if !found { // 播放副本可以重新生成
				row["playback_object_key"], row["playback_status"] = "", ""
			}
		}
		if err := step(); err != nil {
			return err
		}
	}
	for _, row := range versions {
		if key := row.str("package_key"); key != "" {
			newKey, found, err := im.copier.copy("skill-packages", key)
			if err != nil {
				return err
			}
			row["package_key"] = newKey
			row["_missing"] = !found
		}
		if err := step(); err != nil {
			return err
		}
	}
	return nil
}

func (im *legacyImport) writeTable(tx *gorm.DB, table legacyTable) error {
	sch := im.schemas[table.schemaName(tx)]
	rows := im.rows[sch.Table]
	delete(im.rows, sch.Table)
	sort.SliceStable(rows, func(i, j int) bool {
		return legacyTime(rows[i]["created_at"]).Before(legacyTime(rows[j]["created_at"]))
	})
	for _, row := range rows {
		key := table.rowKey(row)
		if table.parent != "" && im.ledger[table.parentOf][row.str(table.parent)] == "" {
			continue // 父记录没有迁移（系统内置内容、无主数据，或新库里已经有自己的版本）
		}
		if table.prepare != nil && !table.prepare(im, row) {
			continue
		}
		values := im.values(sch, row)
		drop := false
		for column, target := range table.refs {
			exists, err := legacyExists(tx, target, map[string]any{"id": values[column]})
			if err != nil {
				return err
			}
			drop = drop || !exists
		}
		if drop {
			continue
		}
		newID, inserted, err := im.insert(tx, table, sch, values)
		if err != nil {
			return fmt.Errorf("%s（%s）：%w", sch.Table, key, err)
		}
		if newID == "" && len(table.key) > 0 && inserted {
			newID = key
		}
		im.note(sch.Table, key, newID)
		if newID != "" && newID != key {
			im.remap[key] = newID
		}
		if err := tx.Create(&LegacyItem{SourceID: im.src.ID, Table: sch.Table, OldID: key, NewID: newID}).Error; err != nil {
			return err
		}
		if inserted {
			im.report.ImportedRows++
			if table.label != "" {
				im.report.Imported[table.label]++
			}
		} else {
			im.report.SkippedRows++
		}
	}
	return nil
}

func (t legacyTable) schemaName(db *gorm.DB) string {
	sch, err := legacySchema(db, t.model)
	if err != nil {
		return ""
	}
	return sch.Table
}

// insert 写入一行。新库已有的内容永远不改。
func (im *legacyImport) insert(tx *gorm.DB, table legacyTable, sch *schema.Schema, values map[string]any) (string, bool, error) {
	primary := map[string]any{}
	for _, field := range sch.PrimaryFields {
		primary[field.DBName] = values[field.DBName]
	}
	exists, err := legacyExists(tx, sch.Table, primary)
	if err != nil {
		return "", false, err
	}
	if exists {
		return "", false, nil
	}
	base := map[string]any{}
	for _, column := range table.rename {
		base[column] = values[column]
	}
	for attempt := 1; ; attempt++ {
		existing, conflict, err := legacyUniqueConflict(tx, sch, values)
		if err != nil {
			return "", false, err
		}
		if !conflict {
			break
		}
		switch {
		case table.conflict == conflictMerge:
			return existing, false, nil
		case table.conflict == conflictRename && attempt <= 200:
			suffix := "（旧版）"
			if attempt > 1 {
				suffix = fmt.Sprintf("（旧版 %d）", attempt)
			}
			for column, value := range base {
				values[column] = clampRunes(fmt.Sprint(value), 220) + suffix
			}
		default:
			return "", false, nil
		}
	}
	if err := tx.Table(sch.Table).Create(values).Error; err != nil {
		return "", false, err
	}
	id, _ := values["id"].(string)
	return id, true, nil
}

func legacyExists(tx *gorm.DB, table string, where map[string]any) (bool, error) {
	var count int64
	err := tx.Table(table).Where(where).Limit(1).Count(&count).Error
	return count > 0, err
}

// legacyUniqueConflict 按模型声明的唯一索引查冲突；含 NULL 的组合不算冲突（与 SQLite 一致）。
func legacyUniqueConflict(tx *gorm.DB, sch *schema.Schema, values map[string]any) (string, bool, error) {
	for _, index := range sch.ParseIndexes() {
		if index.Class != "UNIQUE" || index.Where != "" {
			continue
		}
		where, usable := map[string]any{}, true
		for _, option := range index.Fields {
			value, present := values[option.DBName]
			if !present || value == nil {
				usable = false
				break
			}
			where[option.DBName] = value
		}
		if !usable {
			continue
		}
		var ids []string
		column := sch.PrimaryFieldDBNames[0]
		if err := tx.Table(sch.Table).Where(where).Limit(1).Pluck(column, &ids).Error; err != nil {
			return "", false, err
		}
		if len(ids) > 0 {
			return ids[0], true, nil
		}
	}
	return "", false, nil
}

var legacyLocalResourceURL = regexp.MustCompile(`https?://(?:127\.0\.0\.1|localhost)(?::\d+)?/api/resources/`)

// values 把旧行变成新表的列：只取两边都有的列，新增的列填零值；换掉用户 ID、并入项 ID 和旧版本机地址。
func (im *legacyImport) values(sch *schema.Schema, row legacyRow) map[string]any {
	out := map[string]any{}
	for _, field := range sch.Fields {
		if field.DBName == "" {
			continue
		}
		kind := field.FieldType.Kind()
		value, present := row[strings.ToLower(field.DBName)]
		if raw, isBytes := value.([]byte); isBytes && kind != reflect.Slice {
			value = string(raw)
		}
		if !present || (value == nil && kind != reflect.Pointer) {
			switch {
			case kind == reflect.Pointer:
				continue
			case field.IndirectFieldType == reflect.TypeOf(time.Time{}):
				if field.NotNull || field.DBName == "created_at" || field.DBName == "updated_at" {
					out[field.DBName] = im.now
				}
				continue
			case field.HasDefaultValue:
				continue
			case kind == reflect.String, kind == reflect.Bool, kind >= reflect.Int && kind <= reflect.Float64:
				out[field.DBName] = reflect.Zero(field.FieldType).Interface()
			}
			continue
		}
		if text, isText := value.(string); isText {
			value = im.rewriteText(field.DBName, text)
		}
		out[field.DBName] = value
	}
	return out
}

func (im *legacyImport) rewriteText(column, text string) string {
	if im.oldUsers[text] && (strings.HasSuffix(column, "user_id") || column == "owner_id" || column == "created_by" || column == "cancellation_actor_id") {
		return im.userID
	}
	if strings.HasSuffix(column, "_id") {
		if mapped := im.remap[text]; mapped != "" {
			return mapped
		}
		return text
	}
	if strings.Contains(text, "/api/resources/") {
		text = legacyLocalResourceURL.ReplaceAllString(text, "/api/resources/")
	}
	if strings.HasSuffix(column, "_json") || column == "payload" {
		for from, to := range im.remap {
			if len(from) >= 12 && strings.Contains(text, from) {
				text = strings.ReplaceAll(text, `"`+from+`"`, `"`+to+`"`)
			}
		}
		for user := range im.oldUsers {
			if len(user) >= 12 && strings.Contains(text, user) {
				text = strings.ReplaceAll(text, `"`+user+`"`, `"`+im.userID+`"`)
			}
		}
	}
	return text
}

func legacyTime(value any) time.Time {
	switch v := value.(type) {
	case time.Time:
		return v
	case string:
		for _, layout := range []string{"2006-01-02 15:04:05.999999999-07:00", time.RFC3339Nano, "2006-01-02 15:04:05"} {
			if t, err := time.Parse(layout, v); err == nil {
				return t
			}
		}
	}
	return time.Time{}
}

func prepareLegacyResource(_ *legacyImport, row legacyRow) bool {
	if row.str("status") == string(model.ResourceStatusDeleted) {
		return false
	}
	// object_id 留空：引擎在需要时再建对象记录。upload_key 只用于防重复上传，不参与迁移。
	row["object_id"], row["upload_key"] = "", nil
	return true
}

func prepareLegacyTask(_ *legacyImport, row legacyRow) bool {
	switch model.TaskStatus(row.str("status")) {
	case model.TaskStatusSucceeded, model.TaskStatusFailed, model.TaskStatusCancelled:
	default:
		// 没跑完的任务不能在新引擎里被重新领取、重复扣费。
		row["status"], row["error"] = string(model.TaskStatusCancelled), "从旧版画布迁移，未自动重新生成"
	}
	for _, column := range []string{"lease_owner", "billing_order_id", "route_id", "channel_model_id", "logical_model_id", "logical_model_revision_id", "provider_cancel_status", "media_recovery_json", "media_stage", "poll_stage", "protocol_binding_json"} {
		row[column] = ""
	}
	for _, column := range []string{"lease_expires_at", "next_poll_at", "provider_cancel_next_check_at", "creation_submission_id"} {
		row[column] = nil
	}
	row["agent_execution_ready"] = false
	row["resource_references_indexed"] = false
	if created := legacyTime(row["created_at"]); !created.IsZero() {
		row["created_at_epoch"] = created.Unix()
	}
	row["input_json"] = scrubLegacySecrets(row.str("input_json"))
	return true
}

func prepareLegacyStep(_ *legacyImport, row legacyRow) bool {
	if row.str("status") == string(model.WorkflowStepStatusRunning) {
		row["status"], row["error"] = string(model.WorkflowStepStatusFailed), "从旧版画布迁移，未自动重新执行"
	}
	return true
}

func prepareLegacySkill(_ *legacyImport, row legacyRow) bool {
	return !strings.Contains(strings.ToLower(row.str("source_type")), "builtin")
}

func prepareLegacySkillVersion(im *legacyImport, row legacyRow) bool {
	if missing, _ := row["_missing"].(bool); missing {
		im.report.MissingFiles++
	}
	return true
}

var legacySecretKey = regexp.MustCompile(`(?i)^(.*api[_-]?key.*|.*secret[_-]?key.*|authorization|password|credentials?|access[_-]?token|refresh[_-]?token|token|headers)$`)

// scrubLegacySecrets 去掉任务输入里的旧渠道密钥（用旧实例密钥加密，新引擎也解不开）。
func scrubLegacySecrets(text string) string {
	if strings.TrimSpace(text) == "" {
		return text
	}
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return "{}"
	}
	raw, err := json.Marshal(scrubLegacyValue(value))
	if err != nil {
		return "{}"
	}
	return string(raw)
}

func scrubLegacyValue(value any) any {
	switch item := value.(type) {
	case map[string]any:
		for key, child := range item {
			if legacySecretKey.MatchString(key) {
				delete(item, key)
			} else {
				item[key] = scrubLegacyValue(child)
			}
		}
	case []any:
		for i := range item {
			item[i] = scrubLegacyValue(item[i])
		}
	}
	return value
}

var errLegacyClaimed = errors.New("这份旧版画布数据已由本机的另一个花花账号迁移")
