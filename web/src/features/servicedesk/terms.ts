import { useQuery } from "@tanstack/react-query";
import { useProject } from "@/api/queries";
import { serviceDeskQuery, type ServiceDesk } from "./api";

export type RequesterTerm = ServiceDesk["requesterTerm"];

/** What a desk calls the people it supports: "customer", "customers", "Customer", "Customers". */
export type DeskTerms = { term: RequesterTerm; one: string; many: string; One: string; Many: string };

const cap = (s: string) => s[0].toUpperCase() + s.slice(1);

export function deskTerms(term: RequesterTerm = "customer"): DeskTerms {
  const many = `${term}s`;
  return { term, one: term, many, One: cap(term), Many: cap(many) };
}

export const REQUESTER_TERMS: { value: RequesterTerm; label: string; hint: string }[] = [
  { value: "customer", label: "Customers", hint: "A help desk for people outside the team, or an IT desk." },
  { value: "employee", label: "Employees", hint: "An HR or internal services desk." },
  { value: "colleague", label: "Colleagues", hint: "A team that helps other teams." },
  { value: "client", label: "Clients", hint: "An agency or professional services desk." },
  { value: "requester", label: "Requesters", hint: "Neutral wording for anything else." },
];

/**
 * useDeskTerms gives the wording of a service project's desk ("customer" until it has loaded,
 * and for projects that are not desks). It shares the service desk query with the settings.
 */
export function useDeskTerms(projectKey: string | undefined, service = true): DeskTerms {
  const { data } = useQuery({ ...serviceDeskQuery(projectKey ?? ""), enabled: service && !!projectKey });
  return deskTerms(data?.requesterTerm);
}

/** useProjectDeskTerms is useDeskTerms for a project that may or may not be a service desk. */
export function useProjectDeskTerms(projectKey: string | undefined): DeskTerms {
  const service = useProject(projectKey ?? "").data?.template === "service";
  return useDeskTerms(projectKey, service);
}
