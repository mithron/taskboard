package db

import (
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/oklog/ulid/v2"
	"github.com/tcarac/taskboard/internal/models"
)

var (
	// ErrValidation indicates an invalid request payload (maps to HTTP 400).
	ErrValidation = errors.New("validation error")
	// ErrNotFound indicates a referenced resource does not exist (maps to HTTP 404).
	ErrNotFound = errors.New("not found")
)

const timestampFormat = "2006-01-02T15:04:05.000000000Z"

func formatTimestamp(t time.Time) string {
	return t.UTC().Format(timestampFormat)
}

type querier interface {
	Exec(query string, args ...any) (sql.Result, error)
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
}

var (
	ulidMu      sync.Mutex
	ulidEntropy = ulid.Monotonic(rand.Reader, 0)
)

type Store struct {
	db *sql.DB
}

func NewStore(database *sql.DB) *Store {
	return &Store{db: database}
}

func (s *Store) ClearData() error {
	tables := []string{
		"ticket_history",
		"ticket_dependencies",
		"ticket_labels",
		"subtasks",
		"tickets",
		"labels",
		"teams",
		"projects",
	}

	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("beginning transaction: %w", err)
	}

	for _, table := range tables {
		if _, err := tx.Exec("DELETE FROM " + table); err != nil {
			tx.Rollback()
			return fmt.Errorf("clearing %s: %w", table, err)
		}
	}

	return tx.Commit()
}

func newID() string {
	ulidMu.Lock()
	defer ulidMu.Unlock()
	id, err := ulid.New(ulid.Timestamp(time.Now().UTC()), ulidEntropy)
	if err != nil {
		ulidEntropy = ulid.Monotonic(rand.Reader, 0)
		return ulid.MustNew(ulid.Timestamp(time.Now().UTC()), ulidEntropy).String()
	}
	return id.String()
}

func validateStatus(status string) error {
	switch status {
	case "todo", "in_progress", "done":
		return nil
	default:
		return fmt.Errorf("%w: invalid status %q (must be todo, in_progress, or done)", ErrValidation, status)
	}
}

func validatePriority(priority string) error {
	switch priority {
	case "urgent", "high", "medium", "low":
		return nil
	default:
		return fmt.Errorf("%w: invalid priority %q (must be urgent, high, medium, or low)", ErrValidation, priority)
	}
}

func parseDueDate(raw string) (*time.Time, error) {
	if raw == "" {
		return nil, nil
	}
	parsed, err := time.Parse("2006-01-02", raw)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid dueDate %q (expected YYYY-MM-DD)", ErrValidation, raw)
	}
	utc := parsed.UTC()
	return &utc, nil
}

func (s *Store) ListProjects(status string) ([]models.Project, error) {
	query := "SELECT id, name, prefix, description, icon, color, status, created_at, updated_at FROM projects"
	args := []any{}
	if status != "" {
		query += " WHERE status = ?"
		args = append(args, status)
	}
	query += " ORDER BY created_at DESC"

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var projects []models.Project
	for rows.Next() {
		var p models.Project
		if err := rows.Scan(&p.ID, &p.Name, &p.Prefix, &p.Description, &p.Icon, &p.Color, &p.Status, &p.CreatedAt, &p.UpdatedAt); err != nil {
			return nil, err
		}
		projects = append(projects, p)
	}
	return projects, rows.Err()
}

func (s *Store) GetProject(id string) (*models.Project, error) {
	var p models.Project
	err := s.db.QueryRow(
		"SELECT id, name, prefix, description, icon, color, status, created_at, updated_at FROM projects WHERE id = ?", id,
	).Scan(&p.ID, &p.Name, &p.Prefix, &p.Description, &p.Icon, &p.Color, &p.Status, &p.CreatedAt, &p.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return &p, err
}

func (s *Store) CreateProject(req models.CreateProjectRequest) (*models.Project, error) {
	p := models.Project{
		ID:          newID(),
		Name:        req.Name,
		Prefix:      req.Prefix,
		Description: req.Description,
		Icon:        req.Icon,
		Color:       req.Color,
		Status:      "active",
		CreatedAt:   time.Now(),
		UpdatedAt:   time.Now(),
	}
	if p.Color == "" {
		p.Color = "#3B82F6"
	}

	_, err := s.db.Exec(
		"INSERT INTO projects (id, name, prefix, description, icon, color, status, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)",
		p.ID, p.Name, p.Prefix, p.Description, p.Icon, p.Color, p.Status, p.CreatedAt, p.UpdatedAt,
	)
	return &p, err
}

func (s *Store) UpdateProject(id string, req models.UpdateProjectRequest) (*models.Project, error) {
	p, err := s.GetProject(id)
	if err != nil || p == nil {
		return nil, err
	}

	if req.Name != nil {
		p.Name = *req.Name
	}
	if req.Prefix != nil {
		p.Prefix = *req.Prefix
	}
	if req.Description != nil {
		p.Description = *req.Description
	}
	if req.Icon != nil {
		p.Icon = *req.Icon
	}
	if req.Color != nil {
		p.Color = *req.Color
	}
	if req.Status != nil {
		p.Status = *req.Status
	}
	p.UpdatedAt = time.Now()

	_, err = s.db.Exec(
		"UPDATE projects SET name=?, prefix=?, description=?, icon=?, color=?, status=?, updated_at=? WHERE id=?",
		p.Name, p.Prefix, p.Description, p.Icon, p.Color, p.Status, p.UpdatedAt, p.ID,
	)
	return p, err
}

func (s *Store) DeleteProject(id string) error {
	_, err := s.db.Exec("DELETE FROM projects WHERE id = ?", id)
	return err
}

func (s *Store) ListTeams() ([]models.Team, error) {
	rows, err := s.db.Query("SELECT id, name, color, created_at FROM teams ORDER BY created_at DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var teams []models.Team
	for rows.Next() {
		var t models.Team
		if err := rows.Scan(&t.ID, &t.Name, &t.Color, &t.CreatedAt); err != nil {
			return nil, err
		}
		teams = append(teams, t)
	}
	return teams, rows.Err()
}

func (s *Store) GetTeam(id string) (*models.Team, error) {
	var t models.Team
	err := s.db.QueryRow("SELECT id, name, color, created_at FROM teams WHERE id = ?", id).
		Scan(&t.ID, &t.Name, &t.Color, &t.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return &t, err
}

func (s *Store) CreateTeam(req models.CreateTeamRequest) (*models.Team, error) {
	t := models.Team{
		ID:        newID(),
		Name:      req.Name,
		Color:     req.Color,
		CreatedAt: time.Now(),
	}
	if t.Color == "" {
		t.Color = "#6366F1"
	}

	_, err := s.db.Exec("INSERT INTO teams (id, name, color, created_at) VALUES (?, ?, ?, ?)",
		t.ID, t.Name, t.Color, t.CreatedAt)
	return &t, err
}

func (s *Store) UpdateTeam(id string, req models.UpdateTeamRequest) (*models.Team, error) {
	t, err := s.GetTeam(id)
	if err != nil || t == nil {
		return nil, err
	}

	if req.Name != nil {
		t.Name = *req.Name
	}
	if req.Color != nil {
		t.Color = *req.Color
	}

	_, err = s.db.Exec("UPDATE teams SET name=?, color=? WHERE id=?", t.Name, t.Color, t.ID)
	return t, err
}

func (s *Store) DeleteTeam(id string) error {
	_, err := s.db.Exec("DELETE FROM teams WHERE id = ?", id)
	return err
}

func (s *Store) nextTicketNumber(projectID string) (int, error) {
	var num int
	err := s.db.QueryRow("SELECT COALESCE(MAX(number), 0) + 1 FROM tickets WHERE project_id = ?", projectID).Scan(&num)
	return num, err
}

func (s *Store) ListTickets(filter models.TicketFilter) ([]models.Ticket, error) {
	query := `SELECT t.id, t.project_id, t.team_id, t.number, t.title, t.description,
		t.status, t.priority, t.due_date, t.position, t.created_at, t.updated_at,
		COALESCE(p.prefix, '') as project_prefix
		FROM tickets t LEFT JOIN projects p ON t.project_id = p.id WHERE 1=1`
	args := []any{}

	if filter.ProjectID != "" {
		query += " AND t.project_id = ?"
		args = append(args, filter.ProjectID)
	}
	if filter.TeamID != "" {
		query += " AND t.team_id = ?"
		args = append(args, filter.TeamID)
	}
	if filter.Status != "" {
		query += " AND t.status = ?"
		args = append(args, filter.Status)
	}
	if filter.Priority != "" {
		query += " AND t.priority = ?"
		args = append(args, filter.Priority)
	}
	query += " ORDER BY t.position ASC, t.created_at DESC"

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var tickets []models.Ticket
	for rows.Next() {
		var t models.Ticket
		if err := rows.Scan(&t.ID, &t.ProjectID, &t.TeamID, &t.Number, &t.Title, &t.Description,
			&t.Status, &t.Priority, &t.DueDate, &t.Position, &t.CreatedAt, &t.UpdatedAt,
			&t.ProjectPrefix); err != nil {
			return nil, err
		}
		tickets = append(tickets, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	for i := range tickets {
		tickets[i].Labels, _ = s.getTicketLabels(tickets[i].ID)
		tickets[i].Subtasks, _ = s.getTicketSubtasks(tickets[i].ID)
		tickets[i].BlockedBy, _ = s.getTicketBlockedBy(tickets[i].ID)
	}

	return tickets, nil
}

func (s *Store) TicketExists(id string) (bool, error) {
	return ticketExistsQ(s.db, id)
}

func ticketExistsQ(q querier, id string) (bool, error) {
	var exists int
	err := q.QueryRow("SELECT 1 FROM tickets WHERE id = ?", id).Scan(&exists)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func (s *Store) GetTicket(id string) (*models.Ticket, error) {
	return getTicketQ(s.db, id)
}

func getTicketQ(q querier, id string) (*models.Ticket, error) {
	var t models.Ticket
	err := q.QueryRow(
		`SELECT t.id, t.project_id, t.team_id, t.number, t.title, t.description,
		t.status, t.priority, t.due_date, t.position, t.created_at, t.updated_at,
		COALESCE(p.prefix, '') as project_prefix
		FROM tickets t LEFT JOIN projects p ON t.project_id = p.id WHERE t.id = ?`, id,
	).Scan(&t.ID, &t.ProjectID, &t.TeamID, &t.Number, &t.Title, &t.Description,
		&t.Status, &t.Priority, &t.DueDate, &t.Position, &t.CreatedAt, &t.UpdatedAt,
		&t.ProjectPrefix)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	if t.Labels, err = getTicketLabelsQ(q, t.ID); err != nil {
		return nil, err
	}
	if t.Subtasks, err = getTicketSubtasksQ(q, t.ID); err != nil {
		return nil, err
	}
	if t.BlockedBy, err = getTicketBlockedByQ(q, t.ID); err != nil {
		return nil, err
	}
	if t.History, err = getTicketHistoryQ(q, t.ID); err != nil {
		return nil, err
	}

	return &t, nil
}

func (s *Store) CreateTicket(req models.CreateTicketRequest) (*models.Ticket, error) {
	if strings.TrimSpace(req.Title) == "" {
		return nil, fmt.Errorf("%w: title is required", ErrValidation)
	}

	status := req.Status
	if status == "" {
		status = "todo"
	}
	if err := validateStatus(status); err != nil {
		return nil, err
	}

	priority := req.Priority
	if priority == "" {
		priority = "medium"
	}
	if err := validatePriority(priority); err != nil {
		return nil, err
	}

	var dueDate *time.Time
	if req.DueDate != nil {
		parsed, err := parseDueDate(*req.DueDate)
		if err != nil {
			return nil, err
		}
		dueDate = parsed
	}

	var teamID *string
	if req.TeamID != nil && *req.TeamID != "" {
		teamID = req.TeamID
	}

	tx, err := s.db.Begin()
	if err != nil {
		return nil, fmt.Errorf("beginning transaction: %w", err)
	}
	defer tx.Rollback()

	var num int
	if err := tx.QueryRow("SELECT COALESCE(MAX(number), 0) + 1 FROM tickets WHERE project_id = ?", req.ProjectID).Scan(&num); err != nil {
		return nil, fmt.Errorf("getting next ticket number: %w", err)
	}

	now := time.Now().UTC()
	t := models.Ticket{
		ID:          newID(),
		ProjectID:   req.ProjectID,
		TeamID:      teamID,
		Number:      num,
		Title:       req.Title,
		Description: req.Description,
		Status:      status,
		Priority:    priority,
		DueDate:     dueDate,
		Position:    float64(num) * 1000,
		CreatedAt:   now,
		UpdatedAt:   now,
	}

	var dueDateArg any
	if t.DueDate != nil {
		dueDateArg = *t.DueDate
	}

	_, err = tx.Exec(
		`INSERT INTO tickets (id, project_id, team_id, number, title, description, status, priority, due_date, position, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		t.ID, t.ProjectID, t.TeamID, t.Number, t.Title, t.Description, t.Status, t.Priority, dueDateArg, t.Position, formatTimestamp(now), formatTimestamp(now),
	)
	if err != nil {
		return nil, err
	}

	for _, labelID := range sortedUniqueStrings(req.Labels) {
		if _, err := tx.Exec("INSERT INTO ticket_labels (ticket_id, label_id) VALUES (?, ?)", t.ID, labelID); err != nil {
			return nil, fmt.Errorf("adding label %q: %w", labelID, err)
		}
	}

	for _, blockerID := range sortedUniqueStrings(req.BlockedBy) {
		if _, err := tx.Exec("INSERT INTO ticket_dependencies (ticket_id, blocked_by_id) VALUES (?, ?)", t.ID, blockerID); err != nil {
			return nil, fmt.Errorf("adding dependency %q: %w", blockerID, err)
		}
	}

	if err := recordTicketEventQ(tx, t.ID, "created", "status", "", t.Status, now); err != nil {
		return nil, err
	}

	created, err := getTicketQ(tx, t.ID)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("committing transaction: %w", err)
	}
	return created, nil
}

func (s *Store) UpdateTicket(id string, req models.UpdateTicketRequest) (*models.Ticket, error) {
	if req.Title != nil && strings.TrimSpace(*req.Title) == "" {
		return nil, fmt.Errorf("%w: title cannot be empty", ErrValidation)
	}
	if req.Status != nil {
		if err := validateStatus(*req.Status); err != nil {
			return nil, err
		}
	}
	if req.Priority != nil {
		if err := validatePriority(*req.Priority); err != nil {
			return nil, err
		}
	}
	var parsedDueDate *time.Time
	hasDueDateUpdate := req.DueDate != nil
	if req.DueDate != nil {
		parsed, err := parseDueDate(*req.DueDate)
		if err != nil {
			return nil, err
		}
		parsedDueDate = parsed
	}

	tx, err := s.db.Begin()
	if err != nil {
		return nil, fmt.Errorf("beginning transaction: %w", err)
	}
	defer tx.Rollback()

	t, err := getTicketQ(tx, id)
	if err != nil || t == nil {
		return nil, err
	}

	oldTitle := t.Title
	oldDesc := t.Description
	oldStatus := t.Status
	oldPriority := t.Priority
	oldPosition := t.Position
	oldDueDate := formatDatePtr(t.DueDate)
	oldTeamID := derefString(t.TeamID)
	oldLabelIDs := make([]string, len(t.Labels))
	for i, l := range t.Labels {
		oldLabelIDs[i] = l.ID
	}
	oldBlockedBy := append([]string(nil), t.BlockedBy...)

	if req.Title != nil {
		t.Title = *req.Title
	}
	if req.Description != nil {
		t.Description = *req.Description
	}
	if req.Status != nil {
		t.Status = *req.Status
	}
	if req.Priority != nil {
		t.Priority = *req.Priority
	}
	if req.Position != nil {
		t.Position = *req.Position
	}
	if req.TeamID != nil {
		if *req.TeamID == "" {
			t.TeamID = nil
		} else {
			teamID := *req.TeamID
			t.TeamID = &teamID
		}
	}
	if hasDueDateUpdate {
		t.DueDate = parsedDueDate
	}

	newDueDate := formatDatePtr(t.DueDate)
	newTeamID := derefString(t.TeamID)
	labelsChanged := req.Labels != nil && !stringSetsEqual(oldLabelIDs, req.Labels)
	blockedByChanged := req.BlockedBy != nil && !stringSetsEqual(oldBlockedBy, req.BlockedBy)

	anyChanged := oldTitle != t.Title ||
		oldDesc != t.Description ||
		oldStatus != t.Status ||
		oldPriority != t.Priority ||
		oldPosition != t.Position ||
		oldDueDate != newDueDate ||
		oldTeamID != newTeamID ||
		labelsChanged ||
		blockedByChanged

	if !anyChanged {
		return t, nil
	}

	now := time.Now().UTC()
	t.UpdatedAt = now

	var dueDateArg any
	if t.DueDate != nil {
		dueDateArg = *t.DueDate
	}

	_, err = tx.Exec(
		`UPDATE tickets SET team_id=?, title=?, description=?, status=?, priority=?, due_date=?, position=?, updated_at=? WHERE id=?`,
		t.TeamID, t.Title, t.Description, t.Status, t.Priority, dueDateArg, t.Position, formatTimestamp(now), t.ID,
	)
	if err != nil {
		return nil, err
	}

	if req.Labels != nil {
		if _, err := tx.Exec("DELETE FROM ticket_labels WHERE ticket_id = ?", id); err != nil {
			return nil, err
		}
		for _, labelID := range sortedUniqueStrings(req.Labels) {
			if _, err := tx.Exec("INSERT INTO ticket_labels (ticket_id, label_id) VALUES (?, ?)", id, labelID); err != nil {
				return nil, fmt.Errorf("adding label %q: %w", labelID, err)
			}
		}
	}

	if req.BlockedBy != nil {
		if _, err := tx.Exec("DELETE FROM ticket_dependencies WHERE ticket_id = ?", id); err != nil {
			return nil, err
		}
		for _, blockerID := range sortedUniqueStrings(req.BlockedBy) {
			if _, err := tx.Exec("INSERT INTO ticket_dependencies (ticket_id, blocked_by_id) VALUES (?, ?)", id, blockerID); err != nil {
				return nil, fmt.Errorf("adding dependency %q: %w", blockerID, err)
			}
		}
	}

	if oldStatus != t.Status {
		if err := recordTicketEventQ(tx, id, "moved", "status", oldStatus, t.Status, now); err != nil {
			return nil, err
		}
	}
	if oldPriority != t.Priority {
		if err := recordTicketEventQ(tx, id, "updated", "priority", oldPriority, t.Priority, now); err != nil {
			return nil, err
		}
	}
	if oldTitle != t.Title {
		if err := recordTicketEventQ(tx, id, "updated", "title", oldTitle, t.Title, now); err != nil {
			return nil, err
		}
	}
	if oldDesc != t.Description {
		if err := recordTicketEventQ(tx, id, "updated", "description", "", "", now); err != nil {
			return nil, err
		}
	}
	if oldDueDate != newDueDate {
		if err := recordTicketEventQ(tx, id, "updated", "dueDate", oldDueDate, newDueDate, now); err != nil {
			return nil, err
		}
	}
	if oldTeamID != newTeamID {
		oldTeamName, err := resolveTeamNameQ(tx, oldTeamID)
		if err != nil {
			return nil, err
		}
		newTeamName, err := resolveTeamNameQ(tx, newTeamID)
		if err != nil {
			return nil, err
		}
		if err := recordTicketEventQ(tx, id, "updated", "team", oldTeamName, newTeamName, now); err != nil {
			return nil, err
		}
	}
	if labelsChanged {
		oldLabelNames, err := resolveLabelNamesQ(tx, oldLabelIDs)
		if err != nil {
			return nil, err
		}
		newLabelNames, err := resolveLabelNamesQ(tx, req.Labels)
		if err != nil {
			return nil, err
		}
		if err := recordTicketEventQ(tx, id, "updated", "labels", oldLabelNames, newLabelNames, now); err != nil {
			return nil, err
		}
	}
	if blockedByChanged {
		oldKeys, err := resolveTicketKeysQ(tx, oldBlockedBy)
		if err != nil {
			return nil, err
		}
		newKeys, err := resolveTicketKeysQ(tx, req.BlockedBy)
		if err != nil {
			return nil, err
		}
		if err := recordTicketEventQ(tx, id, "updated", "blockedBy", oldKeys, newKeys, now); err != nil {
			return nil, err
		}
	}

	updated, err := getTicketQ(tx, id)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("committing transaction: %w", err)
	}
	return updated, nil
}

func (s *Store) MoveTicket(id string, req models.MoveTicketRequest) (*models.Ticket, error) {
	if err := validateStatus(req.Status); err != nil {
		return nil, err
	}

	tx, err := s.db.Begin()
	if err != nil {
		return nil, fmt.Errorf("beginning transaction: %w", err)
	}
	defer tx.Rollback()

	old, err := getTicketQ(tx, id)
	if err != nil || old == nil {
		return nil, err
	}

	if old.Status == req.Status && (req.Position == nil || *req.Position == old.Position) {
		return old, nil
	}

	now := time.Now().UTC()
	position := float64(0)
	if req.Position != nil {
		position = *req.Position
	} else {
		var maxPos float64
		if err := tx.QueryRow("SELECT COALESCE(MAX(position), 0) + 1000 FROM tickets WHERE status = ?", req.Status).Scan(&maxPos); err != nil {
			return nil, err
		}
		position = maxPos
	}

	if _, err := tx.Exec("UPDATE tickets SET status=?, position=?, updated_at=? WHERE id=?",
		req.Status, position, formatTimestamp(now), id); err != nil {
		return nil, err
	}

	if old.Status != req.Status {
		if err := recordTicketEventQ(tx, id, "moved", "status", old.Status, req.Status, now); err != nil {
			return nil, err
		}
	}

	moved, err := getTicketQ(tx, id)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("committing transaction: %w", err)
	}
	return moved, nil
}

func (s *Store) DeleteTicket(id string) error {
	_, err := s.db.Exec("DELETE FROM tickets WHERE id = ?", id)
	return err
}

func (s *Store) GetBoard(projectID string) (*models.Board, error) {
	statuses := []string{"todo", "in_progress", "done"}
	board := &models.Board{
		ProjectID: projectID,
		Columns:   make([]models.Column, len(statuses)),
	}

	for i, status := range statuses {
		filter := models.TicketFilter{Status: status}
		if projectID != "" {
			filter.ProjectID = projectID
		}
		tickets, err := s.ListTickets(filter)
		if err != nil {
			return nil, err
		}
		if tickets == nil {
			tickets = []models.Ticket{}
		}
		board.Columns[i] = models.Column{
			Status:  status,
			Tickets: tickets,
		}
	}

	return board, nil
}

func (s *Store) ListLabels() ([]models.Label, error) {
	rows, err := s.db.Query("SELECT id, name, color FROM labels ORDER BY name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var labels []models.Label
	for rows.Next() {
		var l models.Label
		if err := rows.Scan(&l.ID, &l.Name, &l.Color); err != nil {
			return nil, err
		}
		labels = append(labels, l)
	}
	return labels, rows.Err()
}

func (s *Store) CreateLabel(req models.CreateLabelRequest) (*models.Label, error) {
	l := models.Label{ID: newID(), Name: req.Name, Color: req.Color}
	_, err := s.db.Exec("INSERT INTO labels (id, name, color) VALUES (?, ?, ?)", l.ID, l.Name, l.Color)
	return &l, err
}

func (s *Store) UpdateLabel(id string, req models.UpdateLabelRequest) (*models.Label, error) {
	var l models.Label
	err := s.db.QueryRow("SELECT id, name, color FROM labels WHERE id = ?", id).Scan(&l.ID, &l.Name, &l.Color)
	if err != nil {
		return nil, err
	}
	if req.Name != nil {
		l.Name = *req.Name
	}
	if req.Color != nil {
		l.Color = *req.Color
	}
	_, err = s.db.Exec("UPDATE labels SET name=?, color=? WHERE id=?", l.Name, l.Color, l.ID)
	return &l, err
}

func (s *Store) DeleteLabel(id string) error {
	_, err := s.db.Exec("DELETE FROM labels WHERE id = ?", id)
	return err
}

func (s *Store) AddSubtask(ticketID string, req models.CreateSubtaskRequest) (*models.Subtask, error) {
	if strings.TrimSpace(req.Title) == "" {
		return nil, fmt.Errorf("%w: title is required", ErrValidation)
	}

	tx, err := s.db.Begin()
	if err != nil {
		return nil, fmt.Errorf("beginning transaction: %w", err)
	}
	defer tx.Rollback()

	exists, err := ticketExistsQ(tx, ticketID)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, fmt.Errorf("%w: ticket not found", ErrNotFound)
	}

	var maxPos int
	if err := tx.QueryRow("SELECT COALESCE(MAX(position), -1) + 1 FROM subtasks WHERE ticket_id = ?", ticketID).Scan(&maxPos); err != nil {
		return nil, err
	}

	st := models.Subtask{
		ID:       newID(),
		TicketID: ticketID,
		Title:    req.Title,
		Position: maxPos,
	}
	if _, err := tx.Exec("INSERT INTO subtasks (id, ticket_id, title, completed, position) VALUES (?, ?, ?, ?, ?)",
		st.ID, st.TicketID, st.Title, st.Completed, st.Position); err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	if _, err := tx.Exec("UPDATE tickets SET updated_at = ? WHERE id = ?", formatTimestamp(now), ticketID); err != nil {
		return nil, err
	}
	if err := recordTicketEventQ(tx, ticketID, "subtask_added", "subtask", "", st.Title, now); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("committing transaction: %w", err)
	}
	return &st, nil
}

func (s *Store) ToggleSubtask(id string) (*models.Subtask, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, fmt.Errorf("beginning transaction: %w", err)
	}
	defer tx.Rollback()

	var st models.Subtask
	err = tx.QueryRow(
		"UPDATE subtasks SET completed = NOT completed WHERE id = ? RETURNING id, ticket_id, title, completed, position",
		id,
	).Scan(&st.ID, &st.TicketID, &st.Title, &st.Completed, &st.Position)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("%w: subtask not found", ErrNotFound)
	}
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	if _, err := tx.Exec("UPDATE tickets SET updated_at = ? WHERE id = ?", formatTimestamp(now), st.TicketID); err != nil {
		return nil, err
	}
	eventType := "subtask_reopened"
	if st.Completed {
		eventType = "subtask_completed"
	}
	if err := recordTicketEventQ(tx, st.TicketID, eventType, "subtask", "", st.Title, now); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("committing transaction: %w", err)
	}
	return &st, nil
}

func (s *Store) DeleteSubtask(id string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("beginning transaction: %w", err)
	}
	defer tx.Rollback()

	var ticketID, title string
	err = tx.QueryRow("DELETE FROM subtasks WHERE id = ? RETURNING ticket_id, title", id).Scan(&ticketID, &title)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}

	now := time.Now().UTC()
	if _, err := tx.Exec("UPDATE tickets SET updated_at = ? WHERE id = ?", formatTimestamp(now), ticketID); err != nil {
		return err
	}
	if err := recordTicketEventQ(tx, ticketID, "subtask_deleted", "subtask", title, "", now); err != nil {
		return err
	}
	return tx.Commit()
}

func recordTicketEventQ(q querier, ticketID, eventType, field, oldVal, newVal string, at time.Time) error {
	_, err := q.Exec(
		`INSERT INTO ticket_history (id, ticket_id, event_type, field, old_value, new_value, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		newID(), ticketID, eventType, field, oldVal, newVal, formatTimestamp(at),
	)
	return err
}

func (s *Store) GetTicketHistory(ticketID string) ([]models.TicketEvent, error) {
	return getTicketHistoryQ(s.db, ticketID)
}

func getTicketHistoryQ(q querier, ticketID string) ([]models.TicketEvent, error) {
	rows, err := q.Query(
		`SELECT id, ticket_id, event_type, field, old_value, new_value, created_at, rowid
		FROM ticket_history WHERE ticket_id = ? ORDER BY created_at DESC, rowid DESC`,
		ticketID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	type rowWithOrder struct {
		event models.TicketEvent
		rowid int64
	}
	var collected []rowWithOrder
	for rows.Next() {
		var r rowWithOrder
		if err := rows.Scan(&r.event.ID, &r.event.TicketID, &r.event.EventType, &r.event.Field, &r.event.OldValue, &r.event.NewValue, &r.event.CreatedAt, &r.rowid); err != nil {
			return nil, err
		}
		collected = append(collected, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	sort.SliceStable(collected, func(i, j int) bool {
		if !collected[i].event.CreatedAt.Equal(collected[j].event.CreatedAt) {
			return collected[i].event.CreatedAt.After(collected[j].event.CreatedAt)
		}
		return collected[i].rowid > collected[j].rowid
	})

	events := make([]models.TicketEvent, len(collected))
	for i, r := range collected {
		events[i] = r.event
	}
	return events, nil
}

func resolveTeamNameQ(q querier, id string) (string, error) {
	if id == "" {
		return "", nil
	}
	var name string
	err := q.QueryRow("SELECT name FROM teams WHERE id = ?", id).Scan(&name)
	if err == sql.ErrNoRows {
		return id, nil
	}
	if err != nil {
		return "", err
	}
	return name, nil
}

func resolveLabelNamesQ(q querier, ids []string) (string, error) {
	unique := sortedUniqueStrings(ids)
	if len(unique) == 0 {
		return "", nil
	}
	rows, err := q.Query("SELECT id, name FROM labels")
	if err != nil {
		return "", err
	}
	defer rows.Close()
	byID := make(map[string]string)
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			return "", err
		}
		byID[id] = name
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	names := make([]string, len(unique))
	for i, id := range unique {
		if name, ok := byID[id]; ok {
			names[i] = name
		} else {
			names[i] = id
		}
	}
	sort.Strings(names)
	return strings.Join(names, ", "), nil
}

func resolveTicketKeysQ(q querier, ids []string) (string, error) {
	unique := sortedUniqueStrings(ids)
	if len(unique) == 0 {
		return "", nil
	}
	placeholders := make([]string, len(unique))
	args := make([]any, len(unique))
	for i, id := range unique {
		placeholders[i] = "?"
		args[i] = id
	}
	query := fmt.Sprintf(
		`SELECT t.id, COALESCE(p.prefix, ''), t.number
		FROM tickets t LEFT JOIN projects p ON t.project_id = p.id
		WHERE t.id IN (%s)`,
		strings.Join(placeholders, ","),
	)
	rows, err := q.Query(query, args...)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	byID := make(map[string]string, len(unique))
	for rows.Next() {
		var id, prefix string
		var num int
		if err := rows.Scan(&id, &prefix, &num); err != nil {
			return "", err
		}
		if prefix != "" {
			byID[id] = fmt.Sprintf("%s-%d", prefix, num)
		} else {
			byID[id] = fmt.Sprintf("%d", num)
		}
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	keys := make([]string, len(unique))
	for i, id := range unique {
		if key, ok := byID[id]; ok {
			keys[i] = key
		} else {
			keys[i] = id
		}
	}
	sort.Strings(keys)
	return strings.Join(keys, ", "), nil
}

func formatDatePtr(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.Format("2006-01-02")
}

func derefString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func sortedUniqueStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, v := range in {
		if _, ok := seen[v]; !ok {
			seen[v] = struct{}{}
			out = append(out, v)
		}
	}
	sort.Strings(out)
	return out
}

func stringSetsEqual(a, b []string) bool {
	sa := sortedUniqueStrings(a)
	sb := sortedUniqueStrings(b)
	if len(sa) != len(sb) {
		return false
	}
	for i := range sa {
		if sa[i] != sb[i] {
			return false
		}
	}
	return true
}

func (s *Store) getTicketLabels(ticketID string) ([]models.Label, error) {
	return getTicketLabelsQ(s.db, ticketID)
}

func getTicketLabelsQ(q querier, ticketID string) ([]models.Label, error) {
	rows, err := q.Query(
		"SELECT l.id, l.name, l.color FROM labels l JOIN ticket_labels tl ON l.id = tl.label_id WHERE tl.ticket_id = ?",
		ticketID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var labels []models.Label
	for rows.Next() {
		var l models.Label
		if err := rows.Scan(&l.ID, &l.Name, &l.Color); err != nil {
			return nil, err
		}
		labels = append(labels, l)
	}
	return labels, rows.Err()
}

func (s *Store) getTicketSubtasks(ticketID string) ([]models.Subtask, error) {
	return getTicketSubtasksQ(s.db, ticketID)
}

func getTicketSubtasksQ(q querier, ticketID string) ([]models.Subtask, error) {
	rows, err := q.Query(
		"SELECT id, ticket_id, title, completed, position FROM subtasks WHERE ticket_id = ? ORDER BY position",
		ticketID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var subtasks []models.Subtask
	for rows.Next() {
		var st models.Subtask
		if err := rows.Scan(&st.ID, &st.TicketID, &st.Title, &st.Completed, &st.Position); err != nil {
			return nil, err
		}
		subtasks = append(subtasks, st)
	}
	return subtasks, rows.Err()
}

func (s *Store) getTicketBlockedBy(ticketID string) ([]string, error) {
	return getTicketBlockedByQ(s.db, ticketID)
}

func getTicketBlockedByQ(q querier, ticketID string) ([]string, error) {
	rows, err := q.Query("SELECT blocked_by_id FROM ticket_dependencies WHERE ticket_id = ?", ticketID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
