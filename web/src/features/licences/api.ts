import { queryOptions, useMutation, useQueryClient } from "@tanstack/react-query";
import { api, unwrap, type Schemas } from "@/api/client";

export type Licence = Schemas["Licence"];
export type LicenceSeat = Schemas["LicenceSeat"];
export type LicenceInput = Schemas["LicenceInput"];
export type LicencePatch = Schemas["LicencePatch"];
export type LicenceSummary = Schemas["LicenceSummary"];
export type LicenceTotal = Schemas["LicenceTotal"];

/** A project's licence register. */
export const projectLicencesQuery = (projectKey: string) =>
  queryOptions({
    queryKey: ["licences", "project", projectKey],
    queryFn: () => unwrap(api.GET("/projects/{projectKey}/licences", { params: { path: { projectKey } } })),
    staleTime: 15_000,
  });

/** The licences of every project the viewer can browse (optionally only those a person holds a seat of). */
export const allLicencesQuery = (holderId?: string) =>
  queryOptions({
    queryKey: ["licences", "all", holderId ?? ""],
    queryFn: () => unwrap(api.GET("/licences", { params: { query: { holderId } } })),
    staleTime: 15_000,
  });

/** One licence with its seat holders. */
export const licenceQuery = (id: string) =>
  queryOptions({
    queryKey: ["licences", "one", id],
    queryFn: () => unwrap(api.GET("/licences/{licenceId}", { params: { path: { licenceId: id } } })),
    staleTime: 15_000,
  });

const path = (licenceId: string) => ({ params: { path: { licenceId } } });

/** useLicenceMutations are the changes to a register; each refreshes every licence list. */
export function useLicenceMutations() {
  const qc = useQueryClient();
  const refresh = () => qc.invalidateQueries({ queryKey: ["licences"] });
  const create = useMutation({
    mutationFn: ({ projectKey, body }: { projectKey: string; body: LicenceInput }) => unwrap(api.POST("/projects/{projectKey}/licences", { params: { path: { projectKey } }, body })),
    onSuccess: refresh,
  });
  const update = useMutation({
    mutationFn: ({ id, body }: { id: string; body: LicencePatch }) => unwrap(api.PATCH("/licences/{licenceId}", { ...path(id), body })),
    onSuccess: refresh,
  });
  const remove = useMutation({
    mutationFn: (id: string) => unwrap(api.DELETE("/licences/{licenceId}", path(id))),
    onSuccess: refresh,
  });
  const assignSeat = useMutation({
    mutationFn: ({ id, body }: { id: string; body: Schemas["LicenceSeatInput"] }) => unwrap(api.POST("/licences/{licenceId}/seats", { ...path(id), body })),
    onSuccess: refresh,
  });
  const removeSeat = useMutation({
    mutationFn: ({ id, seatId }: { id: string; seatId: string }) => unwrap(api.DELETE("/licences/{licenceId}/seats/{seatId}", { params: { path: { licenceId: id, seatId } } })),
    onSuccess: refresh,
  });
  return { create, update, remove, assignSeat, removeSeat };
}

/** revealKey fetches a licence's key; every call is recorded in the audit log. */
export const revealKey = (id: string) => unwrap(api.POST("/licences/{licenceId}/key/reveal", path(id))).then((r) => r.key);

export type LicenceComment = Schemas["LicenceComment"];
export type LicenceAttachment = Schemas["LicenceAttachment"];

/** The comments on a licence, oldest first. */
export const licenceCommentsQuery = (id: string) =>
  queryOptions({
    queryKey: ["licences", "one", id, "comments"],
    queryFn: () => unwrap(api.GET("/licences/{licenceId}/comments", path(id))).then((r) => r.items),
    staleTime: 15_000,
  });

/** What happened to a licence, newest first. */
export const licenceHistoryQuery = (id: string) =>
  queryOptions({
    queryKey: ["licences", "one", id, "history"],
    queryFn: () => unwrap(api.GET("/licences/{licenceId}/history", path(id))).then((r) => r.items),
    staleTime: 15_000,
  });

/** useLicenceCollab are the changes to one licence's comments and files; each refreshes that licence. */
export function useLicenceCollab(id: string) {
  const qc = useQueryClient();
  const refresh = () => qc.invalidateQueries({ queryKey: ["licences", "one", id] });
  const comment = useMutation({
    mutationFn: (body: string) => unwrap(api.POST("/licences/{licenceId}/comments", { ...path(id), body: { body } })),
    onSuccess: refresh,
  });
  const editComment = useMutation({
    mutationFn: ({ commentId, body }: { commentId: string; body: string }) =>
      unwrap(api.PATCH("/licences/{licenceId}/comments/{commentId}", { params: { path: { licenceId: id, commentId } }, body: { body } })),
    onSuccess: refresh,
  });
  const deleteComment = useMutation({
    mutationFn: (commentId: string) => unwrap(api.DELETE("/licences/{licenceId}/comments/{commentId}", { params: { path: { licenceId: id, commentId } } })),
    onSuccess: refresh,
  });
  const attach = useMutation({
    mutationFn: (file: File) =>
      unwrap(
        api.POST("/licences/{licenceId}/attachments", {
          ...path(id),
          body: { file: file as unknown as string },
          bodySerializer: () => {
            const fd = new FormData();
            fd.append("file", file, file.name);
            return fd;
          },
        }),
      ),
    onSuccess: refresh,
  });
  const deleteAttachment = useMutation({
    mutationFn: (attachmentId: string) => unwrap(api.DELETE("/licence-attachments/{attachmentId}", { params: { path: { attachmentId } } })),
    onSuccess: refresh,
  });
  return { comment, editComment, deleteComment, attach, deleteAttachment };
}
