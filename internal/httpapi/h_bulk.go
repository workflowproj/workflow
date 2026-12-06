package httpapi

import (
	"context"
	"time"

	"github.com/oapi-codegen/nullable"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/workflowproj/workflow/internal/api"
	"github.com/workflowproj/workflow/internal/bulk"
	"github.com/workflowproj/workflow/internal/db/dbq"
)

// Bulk changes: edit, transition or delete many issues in the background.

func (s *Server) CreateBulkOperation(ctx context.Context, req api.CreateBulkOperationRequestObject) (api.CreateBulkOperationResponseObject, error) {
	a, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	b := req.Body
	in := bulk.Input{Action: string(b.Action), IssueKeys: deref(b.IssueKeys), JQL: deref(b.Jql), Notify: b.Notify == nil || *b.Notify}
	if e := b.Edit; e != nil {
		edit := &bulk.Edit{
			LabelsAdd: deref(e.LabelsAdd), LabelsRemove: deref(e.LabelsRemove),
			ReleasesAdd: deref(e.ReleaseIdsAdd), ReleasesRemove: deref(e.ReleaseIdsRemove),
		}
		if e.Priority != nil {
			p := string(*e.Priority)
			edit.Priority = &p
		}
		if e.AssigneeId.IsSpecified() {
			edit.SetAssignee = true
			if !e.AssigneeId.IsNull() {
				id := e.AssigneeId.MustGet()
				edit.AssigneeID = &id
			}
		}
		if e.SprintId.IsSpecified() {
			edit.SetSprint = true
			if !e.SprintId.IsNull() {
				id := e.SprintId.MustGet()
				edit.SprintID = &id
			}
		}
		if e.DueDate.IsSpecified() {
			edit.SetDueDate = true
			if !e.DueDate.IsNull() {
				d := e.DueDate.MustGet().Time
				edit.DueDate = &d
			}
		}
		in.Edit = edit
	}
	if t := b.Transition; t != nil {
		in.Transition = &bulk.Transition{Status: t.Status, Comment: deref(t.Comment)}
	}
	op, err := s.Bulk.Create(ctx, a, in)
	if err != nil {
		return nil, err
	}
	return api.CreateBulkOperation202JSONResponse(bulkView(op)), nil
}

func (s *Server) ListBulkOperations(ctx context.Context, _ api.ListBulkOperationsRequestObject) (api.ListBulkOperationsResponseObject, error) {
	a, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	ops, err := s.Bulk.List(ctx, a)
	if err != nil {
		return nil, err
	}
	out := make(api.ListBulkOperations200JSONResponse, len(ops))
	for n, op := range ops {
		out[n] = bulkView(op)
	}
	return out, nil
}

func (s *Server) GetBulkOperation(ctx context.Context, req api.GetBulkOperationRequestObject) (api.GetBulkOperationResponseObject, error) {
	a, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	op, err := s.Bulk.Get(ctx, a, req.OperationId)
	if err != nil {
		return nil, err
	}
	return api.GetBulkOperation200JSONResponse(bulkView(op)), nil
}

func (s *Server) CancelBulkOperation(ctx context.Context, req api.CancelBulkOperationRequestObject) (api.CancelBulkOperationResponseObject, error) {
	a, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	op, err := s.Bulk.Cancel(ctx, a, req.OperationId)
	if err != nil {
		return nil, err
	}
	return api.CancelBulkOperation200JSONResponse(bulkView(op)), nil
}

func bulkView(op dbq.BulkOperation) api.BulkOperation {
	v := api.BulkOperation{
		Id: op.ID, Action: api.BulkOperationAction(op.Action), Status: api.BulkOperationStatus(op.Status),
		Total: int(op.Total), Processed: int(op.Cursor), Succeeded: int(op.Succeeded), Skipped: int(op.Skipped),
		Problems: []api.BulkProblem{}, Notify: op.Notify, Jql: op.Jql, Error: op.Error, CreatedAt: op.CreatedAt, FinishedAt: op.FinishedAt,
	}
	for _, p := range bulk.Problems(op) {
		v.Problems = append(v.Problems, api.BulkProblem{IssueKey: p.Key, Code: p.Code, Message: p.Message})
	}
	edit, transition := bulk.Params(op)
	if e := edit; e != nil {
		out := &api.BulkEdit{}
		if e.Priority != nil {
			p := api.Priority(*e.Priority)
			out.Priority = &p
		}
		if e.SetAssignee {
			out.AssigneeId = nullableOf(e.AssigneeID)
		}
		if e.SetSprint {
			out.SprintId = nullableOf(e.SprintID)
		}
		if e.SetDueDate {
			if e.DueDate == nil {
				out.DueDate = nullable.NewNullNullable[openapi_types.Date]()
			} else {
				out.DueDate = nullable.NewNullableWithValue(openapi_types.Date{Time: e.DueDate.UTC().Truncate(24 * time.Hour)})
			}
		}
		out.LabelsAdd, out.LabelsRemove = listOrNil(e.LabelsAdd), listOrNil(e.LabelsRemove)
		out.ReleaseIdsAdd, out.ReleaseIdsRemove = listOrNil(e.ReleasesAdd), listOrNil(e.ReleasesRemove)
		v.Edit = out
	}
	if t := transition; t != nil {
		v.Transition = &api.BulkTransition{Status: t.Status}
		if t.Comment != "" {
			v.Transition.Comment = &t.Comment
		}
	}
	return v
}

func nullableOf[T any](p *T) nullable.Nullable[T] {
	if p == nil {
		return nullable.NewNullNullable[T]()
	}
	return nullable.NewNullableWithValue(*p)
}

func listOrNil[T any](l []T) *[]T {
	if len(l) == 0 {
		return nil
	}
	return &l
}
