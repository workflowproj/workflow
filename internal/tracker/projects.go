package tracker

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/workflowproj/workflow/internal/apperr"
	"github.com/workflowproj/workflow/internal/authz"
	"github.com/workflowproj/workflow/internal/branding"
	"github.com/workflowproj/workflow/internal/db"
	"github.com/workflowproj/workflow/internal/db/dbq"
	"github.com/workflowproj/workflow/internal/jobs"
	"github.com/workflowproj/workflow/internal/workflow"
)

var projectKeyPattern = regexp.MustCompile(`^[A-Z][A-Z0-9]{1,9}$`)

type ProjectInput struct {
	Key         string
	Name        string
	Description string
	Template    string
	// OpenRoleKey: role every org member gets; "" makes the project private.
	OpenRoleKey string
	// RisksDecisions turns the Risks and decisions section on or off; nil follows the template.
	RisksDecisions *bool
	// Licences turns the software licence register on; nil leaves it off.
	Licences *bool
	// DeskStarter picks a service desk's starting content (ServiceStarters); "" is the IT one.
	// Only the service template takes it.
	DeskStarter string
}

// ProjectWithAccess pairs a project with the caller's permissions in it.
type ProjectWithAccess struct {
	Project dbq.Project
	Access  authz.Access
}

// ListProjects lists the active (unarchived) projects the actor can browse.
func (s *Service) ListProjects(ctx context.Context, actor *authz.Actor) ([]ProjectWithAccess, error) {
	all, err := s.Q.ListProjects(ctx)
	if err != nil {
		return nil, err
	}
	return s.browsable(ctx, actor, all)
}

// ListArchivedProjects lists the archived projects the actor can browse.
func (s *Service) ListArchivedProjects(ctx context.Context, actor *authz.Actor) ([]ProjectWithAccess, error) {
	all, err := s.Q.ListArchivedProjects(ctx)
	if err != nil {
		return nil, err
	}
	return s.browsable(ctx, actor, all)
}

func (s *Service) browsable(ctx context.Context, actor *authz.Actor, all []dbq.Project) ([]ProjectWithAccess, error) {
	var out []ProjectWithAccess
	for _, p := range all {
		access, err := s.Authz.Access(ctx, actor, p)
		if err != nil {
			return nil, err
		}
		if access.CanBrowse() {
			out = append(out, ProjectWithAccess{p, access})
		}
	}
	return out, nil
}

// BrowsableProjectIDs is the allowed-project list used to filter search in SQL.
func (s *Service) BrowsableProjectIDs(ctx context.Context, actor *authz.Actor) ([]uuid.UUID, error) {
	ps, err := s.ListProjects(ctx, actor)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(ps))
	for i, p := range ps {
		ids[i] = p.Project.ID
	}
	return ids, nil
}

// AllBrowsableProjectIDs adds the archived projects the actor can browse to BrowsableProjectIDs:
// for an archived project's own issue list, and for progress that counts existing work wherever
// it is.
func (s *Service) AllBrowsableProjectIDs(ctx context.Context, actor *authz.Actor) ([]uuid.UUID, error) {
	ids, err := s.BrowsableProjectIDs(ctx, actor)
	if err != nil {
		return nil, err
	}
	archived, err := s.ListArchivedProjects(ctx, actor)
	if err != nil {
		return nil, err
	}
	for _, p := range archived {
		ids = append(ids, p.Project.ID)
	}
	return ids, nil
}

func (s *Service) keyInUse(ctx context.Context, q *dbq.Queries, key string, exceptProject *uuid.UUID) (bool, error) {
	if p, err := q.GetProjectByKey(ctx, key); err == nil {
		return exceptProject == nil || p.ID != *exceptProject, nil
	} else if !db.IsNoRows(err) {
		return false, err
	}
	if p, err := q.GetProjectByAlias(ctx, key); err == nil {
		return exceptProject == nil || p.ID != *exceptProject, nil
	} else if !db.IsNoRows(err) {
		return false, err
	}
	return false, nil
}

func (s *Service) CreateProject(ctx context.Context, actor *authz.Actor, in ProjectInput) (dbq.Project, error) {
	if actor.User == nil || actor.OrgRole == "guest" || actor.IsCustomer() {
		return dbq.Project{}, apperr.Forbidden("guests cannot create projects")
	}
	in.Key = strings.ToUpper(strings.TrimSpace(in.Key))
	if !projectKeyPattern.MatchString(in.Key) {
		return dbq.Project{}, apperr.Invalid("key", "project keys are 2-10 uppercase letters or digits, starting with a letter")
	}
	if strings.TrimSpace(in.Name) == "" {
		return dbq.Project{}, apperr.Invalid("name", "name is required")
	}
	tpl, ok := templateByID(in.Template)
	if !ok {
		return dbq.Project{}, apperr.Invalid("template", "unknown template %q", in.Template)
	}
	if in.DeskStarter != "" {
		if tpl.ID != ServiceTemplate {
			return dbq.Project{}, apperr.Invalid("deskStarter", "only service desks have a starter")
		}
		st, ok := serviceStarter(in.DeskStarter)
		if !ok {
			return dbq.Project{}, apperr.Invalid("deskStarter", "unknown starter %q", in.DeskStarter)
		}
		// The starter's workflow and issue types; the project is a service project all the same.
		st.Template.ID = tpl.ID
		tpl = st.Template
	} else if tpl.ID == ServiceTemplate {
		in.DeskStarter = StarterIT
	}
	var project dbq.Project
	err := s.tx(ctx, func(tx pgx.Tx, q *dbq.Queries) error {
		if used, err := s.keyInUse(ctx, q, in.Key, nil); err != nil {
			return err
		} else if used {
			return apperr.Conflict("duplicate_key", "the key %s is already used by another project", in.Key)
		}
		var openRole *uuid.UUID
		if in.OpenRoleKey != "" {
			r, err := q.GetRoleByKey(ctx, in.OpenRoleKey)
			if err != nil {
				return apperr.Invalid("openRoleKey", "unknown role %q", in.OpenRoleKey)
			}
			openRole = &r.ID
		}
		var err error
		project, err = q.CreateProject(ctx, dbq.CreateProjectParams{
			Key: in.Key, Name: strings.TrimSpace(in.Name), Description: in.Description,
			LeadID: actor.UserID(), Template: tpl.ID, OpenRoleID: openRole,
		})
		if err != nil {
			if db.IsUniqueViolation(err) {
				return apperr.Conflict("duplicate_key", "the key %s is already used", in.Key)
			}
			return err
		}
		admin, err := q.GetRoleByKey(ctx, "admin")
		if err != nil {
			return err
		}
		if _, err := q.AddProjectMember(ctx, dbq.AddProjectMemberParams{ProjectID: project.ID, UserID: actor.UserID(), RoleID: admin.ID}); err != nil {
			return err
		}
		if err := s.applyTemplate(ctx, tx, q, actor, project, tpl); err != nil {
			return err
		}
		on := tpl.RisksDecisions
		if in.RisksDecisions != nil {
			on = *in.RisksDecisions
		}
		if on {
			if project, err = s.installRisksDecisions(ctx, tx, q, actor, project); err != nil {
				return err
			}
		}
		if in.Licences != nil && *in.Licences {
			if project, err = setLicences(ctx, q, actor, project, true); err != nil {
				return err
			}
		}
		if s.AfterCreateProject != nil {
			if err := s.AfterCreateProject(ctx, tx, q, actor, project, in); err != nil {
				return err
			}
		}
		Audit(ctx, q, actor, "project.create", "project", project.ID.String(), &project.ID, projectCreateAudit(project, tpl, in))
		return nil
	})
	if err == nil {
		actor.Forget()
	}
	return project, err
}

// applyTemplate copies the template's workflows, issue types and boards into the project.
func (s *Service) applyTemplate(ctx context.Context, tx pgx.Tx, q *dbq.Queries, actor *authz.Actor, p dbq.Project, tpl Template) error {
	sources, err := tpl.WorkflowSources()
	if err != nil {
		return err
	}
	workflows := map[string]PublishResult{}
	for _, src := range sources {
		res, err := s.createWorkflowTx(ctx, tx, q, actor, &p.ID, src)
		if err != nil {
			return fmt.Errorf("template workflow: %w", err)
		}
		workflows[res.Workflow.Name] = res
	}
	for i, t := range tpl.IssueTypes {
		wf, ok := workflows[t.Workflow]
		if !ok {
			return fmt.Errorf("template %s: issue type %s uses unknown workflow %q", tpl.ID, t.Key, t.Workflow)
		}
		if _, err := q.CreateIssueType(ctx, dbq.CreateIssueTypeParams{
			ProjectID: p.ID, Key: t.Key, Name: t.Name, Icon: t.Icon, Color: t.Color,
			Level: int32(t.Level), Position: int32(i), WorkflowID: wf.Workflow.ID, Kind: cmpOr(t.Kind, KindWork),
		}); err != nil {
			return err
		}
	}
	for i, b := range tpl.Boards {
		board, err := q.CreateBoard(ctx, dbq.CreateBoardParams{
			ProjectID: p.ID, Name: b.Name, Type: b.Type, Swimlanes: "none", DoneRetentionDays: 14, Position: int32(i),
		})
		if err != nil {
			return err
		}
		var cols []BoardColumnInput
		if len(b.Columns) > 0 {
			for _, c := range b.Columns {
				col := BoardColumnInput{Name: c.Name, WipLimit: c.WipLimit}
				for _, name := range c.Statuses {
					if st, err := q.GetStatusByName(ctx, name); err == nil {
						col.StatusIDs = append(col.StatusIDs, st.ID)
					}
				}
				cols = append(cols, col)
			}
		} else if cols, err = s.deriveColumns(ctx, q, p.ID); err != nil {
			return err
		}
		if err := writeColumns(ctx, q, board.ID, cols); err != nil {
			return err
		}
	}
	if tpl.BoardType == "scrum" {
		if _, err := q.CreateSprint(ctx, dbq.CreateSprintParams{ProjectID: p.ID, Name: p.Key + " Sprint 1"}); err != nil {
			return err
		}
	}
	return nil
}

type ProjectPatch struct {
	Key         *string
	Name        *string
	Description *string
	LeadID      **uuid.UUID
	// OpenRoleKey: nil = unchanged, "" = private.
	OpenRoleKey *string
	// Licences turns the software licence register on or off (off hides it and keeps the licences).
	Licences *bool
	// RisksDecisions turns the Risks and decisions section on (installing what is missing) or off.
	RisksDecisions *bool
	// Color is the project's colour (#rrggbb); "" goes back to the default.
	Color *string
}

func (s *Service) UpdateProject(ctx context.Context, actor *authz.Actor, ref string, in ProjectPatch) (dbq.Project, error) {
	p, _, err := s.ProjectFor(ctx, actor, ref, authz.ProjectAdmin)
	if err != nil {
		return p, err
	}
	var out dbq.Project
	err = s.tx(ctx, func(tx pgx.Tx, q *dbq.Queries) error {
		params := dbq.UpdateProjectParams{ID: p.ID, Key: p.Key, Name: p.Name, Description: p.Description, LeadID: p.LeadID, OpenRoleID: p.OpenRoleID}
		if in.Name != nil {
			if strings.TrimSpace(*in.Name) == "" {
				return apperr.Invalid("name", "name is required")
			}
			params.Name = strings.TrimSpace(*in.Name)
		}
		if in.Description != nil {
			params.Description = *in.Description
		}
		if in.LeadID != nil {
			if id := *in.LeadID; id != nil {
				if u, err := q.GetUser(ctx, *id); err != nil || u.DeletedAt != nil {
					return apperr.Invalid("leadId", "user not found")
				} else if u.OrgRole == authz.OrgCustomer {
					return apperr.Invalid("leadId", "%s is a customer: customers use the help centre and cannot lead a project", u.DisplayName)
				}
			}
			params.LeadID = *in.LeadID
		}
		if in.OpenRoleKey != nil {
			if *in.OpenRoleKey == "" {
				params.OpenRoleID = nil
			} else {
				r, err := q.GetRoleByKey(ctx, *in.OpenRoleKey)
				if err != nil {
					return apperr.Invalid("openRoleKey", "unknown role %q", *in.OpenRoleKey)
				}
				params.OpenRoleID = &r.ID
			}
		}
		if in.Key != nil && strings.ToUpper(*in.Key) != p.Key {
			newKey := strings.ToUpper(strings.TrimSpace(*in.Key))
			if !projectKeyPattern.MatchString(newKey) {
				return apperr.Invalid("key", "project keys are 2-10 uppercase letters or digits, starting with a letter")
			}
			if used, err := s.keyInUse(ctx, q, newKey, &p.ID); err != nil {
				return err
			} else if used {
				return apperr.Conflict("duplicate_key", "the key %s is already used by another project", newKey)
			}
			// Keep the old key resolving (links in commits, bookmarks); drop an alias that becomes the key again.
			if err := q.AddProjectKeyAlias(ctx, dbq.AddProjectKeyAliasParams{Key: p.Key, ProjectID: p.ID}); err != nil {
				return err
			}
			if err := q.DeleteProjectKeyAlias(ctx, newKey); err != nil {
				return err
			}
			params.Key = newKey
			Audit(ctx, q, actor, "project.rename_key", "project", p.ID.String(), &p.ID, map[string]any{"from": p.Key, "to": newKey})
		}
		if in.RisksDecisions != nil {
			if err := s.setRisksDecisions(ctx, tx, q, actor, p, *in.RisksDecisions); err != nil {
				return err
			}
		}
		if in.Licences != nil {
			if _, err := setLicences(ctx, q, actor, p, *in.Licences); err != nil {
				return err
			}
		}
		var err error
		out, err = q.UpdateProject(ctx, params)
		if err != nil {
			return err
		}
		if in.Color != nil {
			c, err := branding.CleanColor("color", *in.Color)
			if err != nil {
				return err
			}
			if c != out.Color {
				if err := q.SetProjectColor(ctx, dbq.SetProjectColorParams{ID: out.ID, Color: c}); err != nil {
					return err
				}
				out.Color = c
				Audit(ctx, q, actor, "project.color", "project", p.ID.String(), &p.ID, map[string]any{"color": c})
			}
		}
		return s.emit(ctx, tx, actor, out, nil, "project.updated", nil)
	})
	return out, err
}

// SetProjectLogo replaces a project's logo (project administrators); without data the project
// goes back to its lettered tile. The image was checked by branding.ReadLogo.
func (s *Service) SetProjectLogo(ctx context.Context, actor *authz.Actor, ref string, data []byte, contentType string) (dbq.Project, error) {
	p, _, err := s.ProjectFor(ctx, actor, ref, authz.ProjectAdmin)
	if err != nil {
		return p, err
	}
	err = s.tx(ctx, func(tx pgx.Tx, q *dbq.Queries) error {
		var id *uuid.UUID
		if data != nil {
			created, err := q.CreateLogo(ctx, dbq.CreateLogoParams{Data: data, ContentType: contentType})
			if err != nil {
				return err
			}
			id = &created
		}
		if err := q.SetProjectLogo(ctx, dbq.SetProjectLogoParams{ID: p.ID, LogoID: id}); err != nil {
			return err
		}
		if p.LogoID != nil {
			if err := q.DeleteLogo(ctx, *p.LogoID); err != nil {
				return err
			}
		}
		p.LogoID = id
		Audit(ctx, q, actor, "project.logo", "project", p.ID.String(), &p.ID, map[string]any{"removed": data == nil})
		return s.emit(ctx, tx, actor, p, nil, "project.updated", nil)
	})
	return p, err
}

// DeleteProject deletes a project and everything in it (project administrators). An archived
// project can be deleted too: archiving and then deleting is the usual way out.
func (s *Service) DeleteProject(ctx context.Context, actor *authz.Actor, ref string) error {
	p, access, err := s.ProjectFor(ctx, actor, ref, authz.ProjectBrowse)
	if err != nil {
		return err
	}
	if !access.HasWhenActive(authz.ProjectAdmin) {
		return apperr.Forbidden("you need the %s permission in %s", authz.ProjectAdmin, p.Key)
	}
	// The files kept with the project's licences go with it.
	files, err := s.Q.ProjectLicenceAttachmentKeys(ctx, p.ID)
	if err != nil {
		return err
	}
	err = s.tx(ctx, func(tx pgx.Tx, q *dbq.Queries) error {
		// A programme's initiatives go with it; the team epics under them stay, without them.
		elsewhere, err := q.ProgrammeCrossProjectChildren(ctx, p.ID)
		if err != nil {
			return err
		}
		if err := s.unlinkChildrenElsewhere(ctx, tx, q, actor, p, elsewhere); err != nil {
			return err
		}
		if err := q.DeleteProject(ctx, p.ID); err != nil {
			return err
		}
		Audit(ctx, q, actor, "project.delete", "project", p.ID.String(), nil, map[string]any{"key": p.Key, "name": p.Name})
		return nil
	})
	if err != nil {
		return err
	}
	for _, k := range files {
		if derr := s.Storage.Delete(context.WithoutCancel(ctx), k); derr != nil {
			s.Log.Warn("licence attachment content not deleted", "key", k, "error", derr)
		}
	}
	return nil
}

// ArchiveProject makes a project read-only and hides it from lists, pickers and search
// (project administrators). Archiving an archived project changes nothing.
func (s *Service) ArchiveProject(ctx context.Context, actor *authz.Actor, ref string) (dbq.Project, authz.Access, error) {
	p, access, err := s.ProjectFor(ctx, actor, ref, authz.ProjectBrowse)
	if err != nil {
		return p, access, err
	}
	if !access.HasWhenActive(authz.ProjectAdmin) {
		return p, access, apperr.Forbidden("you need the %s permission in %s", authz.ProjectAdmin, p.Key)
	}
	if p.ArchivedAt != nil {
		return p, access, nil
	}
	out := p
	err = s.tx(ctx, func(tx pgx.Tx, q *dbq.Queries) error {
		var err error
		out, err = q.ArchiveProject(ctx, dbq.ArchiveProjectParams{ID: p.ID, ArchivedBy: actor.UserID()})
		if db.IsNoRows(err) { // archived meanwhile
			out, err = q.GetProject(ctx, p.ID)
			return err
		} else if err != nil {
			return err
		}
		Audit(ctx, q, actor, "project.archive", "project", p.ID.String(), &p.ID, map[string]any{"key": p.Key, "name": p.Name})
		return s.emit(ctx, tx, actor, out, nil, "project.updated", map[string]any{"archived": true})
	})
	if err != nil {
		return p, access, err
	}
	access, err = s.Authz.Access(ctx, actor, out)
	return out, access, err
}

// RestoreProject makes an archived project active again (its project administrators). Scheduled
// rules and SLA breach notifications it missed are not replayed (see automation.RunScheduled and
// servicedesk.CheckBreaches). Restoring an active project changes nothing.
func (s *Service) RestoreProject(ctx context.Context, actor *authz.Actor, ref string) (dbq.Project, authz.Access, error) {
	p, access, err := s.ProjectFor(ctx, actor, ref, authz.ProjectBrowse)
	if err != nil {
		return p, access, err
	}
	if !access.HasWhenActive(authz.ProjectAdmin) {
		return p, access, apperr.Forbidden("you need the %s permission in %s", authz.ProjectAdmin, p.Key)
	}
	if p.ArchivedAt == nil {
		return p, access, nil
	}
	out := p
	err = s.tx(ctx, func(tx pgx.Tx, q *dbq.Queries) error {
		var err error
		if out, err = q.RestoreProject(ctx, p.ID); err != nil {
			return err
		}
		Audit(ctx, q, actor, "project.restore", "project", p.ID.String(), &p.ID, map[string]any{"key": p.Key, "name": p.Name})
		return s.emit(ctx, tx, actor, out, nil, "project.updated", map[string]any{"archived": false})
	})
	if err != nil {
		return p, access, err
	}
	access, err = s.Authz.Access(ctx, actor, out)
	return out, access, err
}

// ---------------------------------------------------------------------------
// Members

func (s *Service) ListMembers(ctx context.Context, actor *authz.Actor, ref string) ([]dbq.ListProjectMembersRow, error) {
	p, _, err := s.ProjectFor(ctx, actor, ref, authz.ProjectBrowse)
	if err != nil {
		return nil, err
	}
	return s.Q.ListProjectMembers(ctx, p.ID)
}

func (s *Service) AddMember(ctx context.Context, actor *authz.Actor, ref string, userID, groupID *uuid.UUID, roleKey string) (dbq.ProjectMember, error) {
	p, _, err := s.ProjectFor(ctx, actor, ref, authz.ProjectAdmin)
	if err != nil {
		return dbq.ProjectMember{}, err
	}
	if (userID == nil) == (groupID == nil) {
		return dbq.ProjectMember{}, apperr.BadRequest("set exactly one of userId or groupId")
	}
	role, err := s.Q.GetRoleByKey(ctx, roleKey)
	if err != nil {
		return dbq.ProjectMember{}, apperr.Invalid("roleKey", "unknown role %q", roleKey)
	}
	if userID != nil {
		if u, err := s.Q.GetUser(ctx, *userID); err == nil && u.OrgRole == authz.OrgCustomer {
			return dbq.ProjectMember{}, apperr.Invalid("userId", "%s is a customer: customers use the portal. Change their organisation role to make them an agent.", u.DisplayName)
		}
	}
	var m dbq.ProjectMember
	err = s.tx(ctx, func(tx pgx.Tx, q *dbq.Queries) error {
		var err error
		m, err = q.AddProjectMember(ctx, dbq.AddProjectMemberParams{ProjectID: p.ID, UserID: userID, GroupID: groupID, RoleID: role.ID})
		if err != nil {
			if db.IsUniqueViolation(err) {
				return apperr.Conflict("already_member", "already a member of the project; change their role instead")
			}
			if db.IsForeignKeyViolation(err) {
				return apperr.BadRequest("user or group not found")
			}
			return err
		}
		Audit(ctx, q, actor, "project.member_add", "project", p.ID.String(), &p.ID, map[string]any{"userId": userID, "groupId": groupID, "role": roleKey})
		return nil
	})
	return m, err
}

func (s *Service) UpdateMember(ctx context.Context, actor *authz.Actor, ref string, memberID uuid.UUID, roleKey string) (dbq.ProjectMember, error) {
	p, _, err := s.ProjectFor(ctx, actor, ref, authz.ProjectAdmin)
	if err != nil {
		return dbq.ProjectMember{}, err
	}
	role, err := s.Q.GetRoleByKey(ctx, roleKey)
	if err != nil {
		return dbq.ProjectMember{}, apperr.Invalid("roleKey", "unknown role %q", roleKey)
	}
	m, err := s.Q.UpdateProjectMemberRole(ctx, dbq.UpdateProjectMemberRoleParams{ID: memberID, ProjectID: p.ID, RoleID: role.ID})
	if err != nil {
		return m, apperr.NotFound("member")
	}
	Audit(ctx, s.Q, actor, "project.member_role", "project", p.ID.String(), &p.ID, map[string]any{"memberId": memberID, "role": roleKey})
	return m, nil
}

func (s *Service) RemoveMember(ctx context.Context, actor *authz.Actor, ref string, memberID uuid.UUID) error {
	p, _, err := s.ProjectFor(ctx, actor, ref, authz.ProjectAdmin)
	if err != nil {
		return err
	}
	if _, err := s.Q.GetProjectMember(ctx, dbq.GetProjectMemberParams{ID: memberID, ProjectID: p.ID}); err != nil {
		return apperr.NotFound("member")
	}
	if err := s.Q.RemoveProjectMember(ctx, dbq.RemoveProjectMemberParams{ID: memberID, ProjectID: p.ID}); err != nil {
		return err
	}
	Audit(ctx, s.Q, actor, "project.member_remove", "project", p.ID.String(), &p.ID, map[string]any{"memberId": memberID})
	return nil
}

// AssignableUsers lists people who can browse the project (for assignee pickers). Customers
// are left out in the query, so that a help desk's many customers never crowd agents out of
// the candidates checked.
func (s *Service) AssignableUsers(ctx context.Context, actor *authz.Actor, ref, q string, limit int) ([]dbq.User, error) {
	p, _, err := s.ProjectFor(ctx, actor, ref, authz.ProjectBrowse)
	if err != nil {
		return nil, err
	}
	candidates, err := s.Q.SearchUsers(ctx, dbq.SearchUsersParams{Q: q, ExcludeCustomers: true, Lim: int32(max(limit*4, 100))})
	if err != nil {
		return nil, err
	}
	var out []dbq.User
	for _, u := range candidates {
		ok, err := s.userCanBrowse(ctx, u, p)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, u)
			if len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

// userCanBrowse evaluates another user's access (for assignee validation; notify.canBrowse
// applies the same rule to notification emails).
// UserCanBrowse reports whether a person (not the actor) can browse a project.
func (s *Service) UserCanBrowse(ctx context.Context, u dbq.User, p dbq.Project) (bool, error) {
	return s.userCanBrowse(ctx, u, p)
}

func (s *Service) userCanBrowse(ctx context.Context, u dbq.User, p dbq.Project) (bool, error) {
	if !u.Active || u.DeletedAt != nil {
		return false, nil
	}
	role, err := s.EffectiveOrgRole(ctx, u)
	if err != nil {
		return false, err
	}
	access, err := s.Authz.Access(ctx, authz.UserActor(u, role), p)
	if err != nil {
		return false, err
	}
	return access.CanBrowse(), nil
}

// EffectiveOrgRole combines a user's own role with roles mapped from their groups. Customers
// stay customers: only changing their own role gives them more.
func (s *Service) EffectiveOrgRole(ctx context.Context, u dbq.User) (string, error) {
	return EffectiveOrgRoleWith(ctx, s.Q, u)
}

// EffectiveOrgRoleWith is EffectiveOrgRole read through q (a caller's transaction).
func EffectiveOrgRoleWith(ctx context.Context, q *dbq.Queries, u dbq.User) (string, error) {
	role := u.OrgRole
	if role == authz.OrgCustomer {
		return role, nil
	}
	roles, err := q.EffectiveOrgRoles(ctx, u.ID)
	if err != nil {
		return role, err
	}
	for _, r := range roles {
		role = authz.HigherOrgRole(role, r)
	}
	return role, nil
}

func (s *Service) Labels(ctx context.Context, actor *authz.Actor, ref string) ([]string, error) {
	p, _, err := s.ProjectFor(ctx, actor, ref, authz.ProjectBrowse)
	if err != nil {
		return nil, err
	}
	return s.Q.ProjectLabels(ctx, p.ID)
}

// ---------------------------------------------------------------------------
// Issue types

type IssueTypeInput struct {
	Key         string
	Name        string
	Description string
	Icon        string
	Color       string
	Level       int
	// Kind is work (the default), risk or decision; fixed once created.
	Kind       string
	WorkflowID uuid.UUID
}

func (s *Service) checkWorkflowForProject(ctx context.Context, q *dbq.Queries, p dbq.Project, workflowID uuid.UUID) error {
	wf, err := q.GetWorkflow(ctx, workflowID)
	if err != nil {
		return apperr.Invalid("workflowId", "workflow not found")
	}
	if wf.ProjectID != nil && *wf.ProjectID != p.ID {
		return apperr.Invalid("workflowId", "that workflow belongs to another project")
	}
	if wf.CurrentVersion == 0 {
		return apperr.Invalid("workflowId", "that workflow has no published version")
	}
	return nil
}

func (s *Service) CreateIssueType(ctx context.Context, actor *authz.Actor, ref string, in IssueTypeInput) (dbq.IssueType, error) {
	p, _, err := s.ProjectFor(ctx, actor, ref, authz.ProjectAdmin)
	if err != nil {
		return dbq.IssueType{}, err
	}
	if err := s.checkWorkflowForProject(ctx, s.Q, p, in.WorkflowID); err != nil {
		return dbq.IssueType{}, err
	}
	in.Kind = cmpOr(in.Kind, KindWork)
	if !slices.Contains(issueTypeKinds, in.Kind) {
		return dbq.IssueType{}, apperr.Invalid("kind", "kind must be work, risk or decision")
	}
	if in.Level < -1 || in.Level > 2 {
		return dbq.IssueType{}, apperr.Invalid("level", "levels are -1 (sub-task), 0 (standard), 1 (epic) or 2")
	}
	if in.Kind != KindWork && in.Level != 0 {
		return dbq.IssueType{}, apperr.Invalid("level", "risk and decision types are standard issue types (level 0)")
	}
	if in.Icon == "" {
		in.Icon = "task"
	}
	if in.Color == "" {
		in.Color = "#4f7cff"
	}
	var t dbq.IssueType
	err = s.tx(ctx, func(tx pgx.Tx, q *dbq.Queries) error {
		existing, err := q.ListIssueTypes(ctx, p.ID)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(existing, func(e dbq.ListIssueTypesRow) bool { return e.Key == in.Key }) {
			return apperr.Conflict("duplicate_type", "an issue type with key %q already exists", in.Key)
		}
		t, err = q.CreateIssueType(ctx, dbq.CreateIssueTypeParams{
			ProjectID: p.ID, Key: in.Key, Name: in.Name, Description: in.Description, Icon: in.Icon, Color: in.Color,
			Level: int32(in.Level), Position: int32(len(existing)), WorkflowID: in.WorkflowID, Kind: in.Kind,
		})
		if db.IsUniqueViolation(err) {
			return apperr.Conflict("duplicate_type", "an issue type with key %q already exists", in.Key)
		} else if err != nil {
			return err
		}
		// Risk and decision types get their kind's fields.
		if in.Kind != KindWork {
			return s.ensureKindFields(ctx, q, p, in.Kind, in.Key)
		}
		return nil
	})
	return t, err
}

type IssueTypePatch struct {
	Name, Description, Icon, Color *string
	WorkflowID                     *uuid.UUID
	StatusMapping                  map[string]string
}

// UpdateIssueType changes presentation and, optionally, the type -> workflow mapping. Moving to a
// new workflow re-pins the type's issues through the migration job; statuses that do not exist
// in the new workflow must be mapped.
func (s *Service) UpdateIssueType(ctx context.Context, actor *authz.Actor, ref string, typeID uuid.UUID, in IssueTypePatch) (dbq.IssueType, error) {
	p, _, err := s.ProjectFor(ctx, actor, ref, authz.ProjectAdmin)
	if err != nil {
		return dbq.IssueType{}, err
	}
	var out dbq.IssueType
	err = s.tx(ctx, func(tx pgx.Tx, q *dbq.Queries) error {
		t, err := q.GetIssueType(ctx, typeID)
		if err != nil || t.ProjectID != p.ID {
			return apperr.NotFound("issue type")
		}
		params := dbq.UpdateIssueTypeParams{ID: t.ID, Name: t.Name, Description: t.Description, Icon: t.Icon, Color: t.Color, WorkflowID: t.WorkflowID}
		if in.Name != nil {
			params.Name = *in.Name
		}
		if in.Description != nil {
			params.Description = *in.Description
		}
		if in.Icon != nil {
			params.Icon = *in.Icon
		}
		if in.Color != nil {
			params.Color = *in.Color
		}
		remap := in.WorkflowID != nil && *in.WorkflowID != t.WorkflowID
		statusMap := map[string]string{}
		var moves statusMoves
		if remap {
			if err := s.checkWorkflowForProject(ctx, q, p, *in.WorkflowID); err != nil {
				return err
			}
			def, _, err := currentVersion(ctx, q, *in.WorkflowID)
			if err != nil {
				return err
			}
			// Boards follow the mapping for the old workflow's statuses the new one lacks.
			moves = statusMoves{def: def, mapping: in.StatusMapping}
			old, _, err := currentVersion(ctx, q, t.WorkflowID)
			if err != nil {
				return err
			}
			for _, st := range old.Statuses {
				moves.add(st.ID, st.Name)
			}
			missing := apperr.New(http.StatusUnprocessableEntity, "status_mapping_required", "Some issues are in statuses the new workflow does not have; map them")
			rows, err := tx.Query(ctx, `SELECT i.status_id, s.name, count(*) FROM issues i JOIN statuses s ON s.id = i.status_id WHERE i.type_id = $1 GROUP BY 1, 2`, t.ID)
			if err != nil {
				return err
			}
			type usage struct {
				id   uuid.UUID
				name string
				n    int
			}
			var used []usage
			for rows.Next() {
				var u usage
				if err := rows.Scan(&u.id, &u.name, &u.n); err != nil {
					rows.Close()
					return err
				}
				used = append(used, u)
			}
			rows.Close()
			for _, u := range used {
				if def.HasStatus(u.id) {
					continue
				}
				target, ok := def.StatusByName(lookupMapping(in.StatusMapping, u.name))
				if !ok {
					missing.Fields = append(missing.Fields, apperr.FieldError{Field: u.name, Message: fmt.Sprintf("%s in %q", plural(u.n, "issue is", "issues are"), u.name)})
					continue
				}
				statusMap[u.id.String()] = target.ID.String()
				moves.add(u.id, u.name)
			}
			if len(missing.Fields) > 0 {
				return missing
			}
			params.WorkflowID = *in.WorkflowID
		}
		out, err = q.UpdateIssueType(ctx, params)
		if err != nil {
			return err
		}
		// Boards show work only, so a risk or decision type's statuses never need a column.
		if remap && t.Kind == KindWork {
			if err := s.showMovedStatuses(ctx, tx, q, actor, []uuid.UUID{p.ID}, moves.list); err != nil {
				return err
			}
		}
		if remap && s.Jobs != nil {
			if _, err := s.Jobs.InsertTx(ctx, tx, jobs.WorkflowMigrate{WorkflowID: params.WorkflowID, Mapping: statusMap}, nil); err != nil {
				return err
			}
			Audit(ctx, q, actor, "issue_type.workflow_change", "issue_type", t.ID.String(), &p.ID, map[string]any{"type": t.Key, "workflowId": params.WorkflowID})
		}
		return nil
	})
	return out, err
}

func (s *Service) DeleteIssueType(ctx context.Context, actor *authz.Actor, ref string, typeID uuid.UUID) error {
	p, _, err := s.ProjectFor(ctx, actor, ref, authz.ProjectAdmin)
	if err != nil {
		return err
	}
	t, err := s.Q.GetIssueType(ctx, typeID)
	if err != nil || t.ProjectID != p.ID {
		return apperr.NotFound("issue type")
	}
	n, err := s.Q.CountIssuesOfType(ctx, t.ID)
	if err != nil {
		return err
	}
	if n > 0 {
		return apperr.Conflict("type_in_use", "%s this type; change their type first", plural(int(n), "issue uses", "issues use"))
	}
	if err := s.Q.DeleteIssueType(ctx, t.ID); db.IsForeignKeyViolation(err) {
		return apperr.Conflict("type_in_use", "request types create issues of this type; change them first")
	} else if err != nil {
		return err
	}
	return nil
}

// projectStatuses returns the statuses used by the workflows of the project's work types,
// ordered by category then by their order in the workflows.
func (s *Service) projectStatuses(ctx context.Context, q *dbq.Queries, projectID uuid.UUID) ([]workflow.Status, error) {
	types, err := q.ListIssueTypes(ctx, projectID)
	if err != nil {
		return nil, err
	}
	seenWf := map[uuid.UUID]bool{}
	seen := map[uuid.UUID]bool{}
	var out []workflow.Status
	// Standard types first so their workflow defines the column order.
	slices.SortStableFunc(types, func(a, b dbq.ListIssueTypesRow) int { return absLevel(a.Level) - absLevel(b.Level) })
	for _, t := range types {
		// Risks and decisions are never on a board, so their statuses are not columns.
		if seenWf[t.WorkflowID] || t.Kind != KindWork {
			continue
		}
		seenWf[t.WorkflowID] = true
		def, _, err := currentVersion(ctx, q, t.WorkflowID)
		if err != nil {
			return nil, err
		}
		for _, st := range def.Statuses {
			if !seen[st.ID] {
				seen[st.ID] = true
				out = append(out, st)
			}
		}
	}
	rank := map[string]int{"todo": 0, "in_progress": 1, "done": 2}
	slices.SortStableFunc(out, func(a, b workflow.Status) int { return rank[a.Category] - rank[b.Category] })
	return out, nil
}

func absLevel(l int32) int {
	if l < 0 {
		return int(-l) * 2
	}
	return int(l)
}

// setLicences turns a project's software licence register on or off. Off hides the section and
// keeps the licences.
func setLicences(ctx context.Context, q *dbq.Queries, actor *authz.Actor, p dbq.Project, on bool) (dbq.Project, error) {
	if p.Licences == on {
		return p, nil
	}
	out, err := q.SetProjectLicences(ctx, dbq.SetProjectLicencesParams{ID: p.ID, Licences: on})
	if err != nil {
		return p, err
	}
	Audit(ctx, q, actor, "project.licences", "project", p.ID.String(), &p.ID, map[string]any{"on": on})
	return out, nil
}

func projectCreateAudit(p dbq.Project, tpl Template, in ProjectInput) map[string]any {
	out := map[string]any{"key": p.Key, "template": tpl.ID}
	if in.DeskStarter != "" {
		out["deskStarter"] = in.DeskStarter
	}
	return out
}
