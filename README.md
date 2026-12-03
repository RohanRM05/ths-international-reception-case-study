# THS International Reception — Software Development Case Study

**Min Kumar Kshatri** · IT Manager, THS International Reception at KTH · 2025–2026

![Go](https://img.shields.io/badge/Go-Echo-00ADD8?logo=go&logoColor=white)
![TypeScript](https://img.shields.io/badge/TypeScript-React-3178C6?logo=typescript&logoColor=white)
![PostgreSQL](https://img.shields.io/badge/PostgreSQL-4169E1?logo=postgresql&logoColor=white)
![Docker](https://img.shields.io/badge/Docker-Compose-2496ED?logo=docker&logoColor=white)
![React Query](https://img.shields.io/badge/TanStack-React%20Query-FF4154?logo=reactquery&logoColor=white)

> A technical case study of my work on the platform that THS International Reception uses to run events and bookings for incoming international students at KTH Royal Institute of Technology.

---

## Contents

- [Overview](#overview)
- [My role](#my-role)
- [Technology stack](#technology-stack)
- [Feature: Force deletion of events with bookings](#feature-force-deletion-of-events-with-bookings)
  - [The problem](#the-problem)
  - [Design](#design)
  - [Backend implementation (Go)](#backend-implementation-go)
  - [Frontend implementation (React / TypeScript)](#frontend-implementation-react--typescript)
  - [Testing](#testing)
- [Code review](#code-review)
- [Engineering practices](#engineering-practices)
- [What I learned](#what-i-learned)
- [Confidentiality](#confidentiality)

---

## Overview

THS International Reception welcomes and supports international students arriving at KTH. Its platform lets students sign up for reception events, and lets administrators create events, manage bookings, track payments and handle attendance.

The system is split into separate services maintained by a small student development team:

| Service      | Stack                          | Responsibility                                    |
| ------------ | ------------------------------ | ------------------------------------------------- |
| **backend**  | Go, Echo, sqlx                 | REST API, authentication, roles, business logic   |
| **frontend** | React, TypeScript, React Query | Student portal and admin interface                |
| **database** | PostgreSQL (PL/pgSQL)          | Events, bookings, payments, accounts              |

Work is organised through GitHub issues, feature branches and pull requests with required peer review, automated tests with coverage reporting, and preview deployments for every frontend branch.

## My role

**IT Manager — Software Development**

- Full-stack feature development across the Go backend and React frontend
- REST API design and role-based access control
- PostgreSQL queries and transactional data operations
- Backend unit testing with mocks, and local testing of authenticated API requests
- Local development environment with Docker and Docker Compose
- Reviewing teammates' pull requests

## Technology stack

| Category          | Technologies                                  |
| ----------------- | --------------------------------------------- |
| Backend           | Go, Echo, sqlx                                |
| Frontend          | React, TypeScript, TanStack React Query       |
| Database          | PostgreSQL                                    |
| API               | REST, JWT authentication                      |
| Testing           | Go `testing`, testify, gomock                 |
| Infrastructure    | Docker, Docker Compose, GitHub Actions        |
| Collaboration     | Git, GitHub issues, pull requests, code review |

---

## Feature: Force deletion of events with bookings

An end-to-end feature that I designed and implemented across both the backend and the frontend.

| | Backend | Frontend |
|---|---|---|
| **Pull request** | `backend#1050` | `frontend#2374` |
| **Issue** | `backend#1022` | `frontend#2373` |
| **Branch** | `feature/1022-delete-booked-events` | `feature/2373-force-delete-event` |
| **Language** | Go | TypeScript / React |

### The problem

Administrators could not delete an event once anyone had booked it. The API rejected the request, and the admin UI showed a dead-end dialog telling them to remove every booked user by hand first. For events that were cancelled or created by mistake, this was slow and error-prone.

The requirements were:

1. Allow an event *with* bookings to be deleted, but only as an explicit, deliberate action.
2. Restrict that action to **Admin** users.
3. Remove dependent data (bookings and payment assignments) safely, without corrupting the database if anything fails midway.
4. Keep a record of what was deleted, for traceability and possible recovery.
5. Make the consequences clear to the admin in the UI before they confirm.

### Design

I kept the existing endpoint and added an opt-in query parameter, so the default behaviour stays unchanged and existing clients are unaffected:

```
DELETE /admin/{projectID}/event/{eventID}             → fails if the event has bookings (unchanged)
DELETE /admin/{projectID}/event/{eventID}?force=true  → Admin only: deletes bookings, then the event
```

```mermaid
sequenceDiagram
    actor Admin
    participant UI as Admin UI (React)
    participant API as Echo API (Go)
    participant DB as PostgreSQL

    Admin->>UI: Click "Delete event"
    UI->>UI: Event has N bookings → show warning dialog
    Admin->>UI: CONFIRM DELETE
    UI->>API: DELETE /admin/:pid/event/:id?force=true
    API->>API: forceAdminAccess → require Admin role
    API->>DB: BEGIN
    API->>DB: Read bookings for event
    API->>DB: DELETE booking_payment_assignment
    API->>DB: DELETE booking
    API->>DB: DELETE event
    API->>DB: COMMIT
    API->>API: Log each deleted booking
    API-->>UI: 200 { deleted: true }
    UI-->>Admin: "Event deleted successfully"
```

Key decisions:

- **Opt-in, not default.** Without `force=true` the endpoint behaves exactly as before, so no existing caller can delete bookings by accident.
- **Authorization depends on the request.** A normal delete keeps its existing permissions. A forced delete additionally requires the Admin role.
- **One transaction.** Payment assignments, bookings and the event are deleted inside a single database transaction, so the system is never left with orphaned bookings or a half-deleted event.
- **Payment records are kept.** Only the link between a booking and a payment is removed. The payment records themselves stay intact for accounting.
- **Log after commit.** Deleted bookings are logged only once the transaction has succeeded, so the log never describes a deletion that was rolled back.

### Backend implementation (Go)

**Role-gated middleware.** A small wrapper applies the Admin check only when the request asks for a forced delete, reusing the project's existing `adminAccess` role middleware:

```go
func forceAdminAccess(h echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		if c.QueryParam("force") == "true" {
			return adminAccess(h)(c)
		}
		return h(c)
	}
}

// Route registration
adminGroup.DELETE("/:projectID/event/:eventID", forceAdminAccess(event.DeleteEvent))
```

**Transactional deletion.** The data layer reads the event's bookings, refuses non-forced deletes when bookings exist, and removes dependent rows in the correct order before deleting the event:

```go
func Event(dbo *db.DB, eventID int64, force bool) error {
	var deletedBookings []db.Ticket

	err := dbo.WithTransaction(func(tx *sqlx.Tx) error {
		tickets, err := read.AttendingEvent(dbo, eventID, tx)
		if err != nil {
			return err
		}
		if tickets == nil {
			return fmt.Errorf("Could not retrieve event bookings")
		}
		if len(*tickets) > 0 && !force {
			return fmt.Errorf("Can't delete event with active bookings")
		}

		if force && len(*tickets) > 0 {
			deletedBookings = append(deletedBookings, (*tickets)...)

			// Delete payment assignments, but preserve payment records.
			stmt := dbo.GetPreparedTx(tx, "admin/event/deleteBookingPaymentAssignments")
			if _, err := stmt.Exec(eventID); err != nil {
				return err
			}

			// Delete all bookings belonging to the event.
			stmt = dbo.GetPreparedTx(tx, "admin/event/deleteBookings")
			if _, err := stmt.Exec(eventID); err != nil {
				return err
			}
		}

		// Finally delete the event.
		stmt := dbo.GetPreparedTx(tx, "admin/event/delete")
		_, err = stmt.Exec(eventID)
		return err
	})
	if err != nil {
		return err
	}

	// Log deleted bookings only after the transaction succeeds.
	for _, ticket := range deletedBookings {
		log.Printf("Force deleted booking %d from event %d (account: %d, ...)", // abbreviated
			ticket.BookingId, eventID, ticket.AccountId /* ... */)
	}
	return nil
}
```

**SQL.** Two new prepared statements, executed in dependency order:

```sql
-- admin/event/deleteBookingPaymentAssignments
DELETE FROM booking_payment_assignment
WHERE booking_id IN (SELECT booking_id FROM booking WHERE event_id = $1);

-- admin/event/deleteBookings
DELETE FROM booking WHERE event_id = $1;
```

The `force` flag is passed through each layer (HTTP handler → repository interface → database function), and I updated the gomock mock to match the new repository signature.

→ Full excerpt: [`code-samples/backend/force_delete_event.go`](code-samples/backend/force_delete_event.go)

### Frontend implementation (React / TypeScript)

Before this change, the admin UI blocked deletion with an error dialog. I replaced that with a single confirmation flow that adapts to the event's state:

- **No bookings:** the normal "Are you sure?" confirmation, unchanged.
- **Has bookings:** a warning that states, in bold, how many users are booked and that their bookings will be permanently deleted. The confirm button reads **CONFIRM DELETE**.

```tsx
<Dialog
  isOpen={deleteEvent.deleteConfirmOpen}
  title={deleteEvent.bookingCount > 0 ? 'Warning: Event Has Bookings' : 'Reminder'}
  question={
    deleteEvent.bookingCount > 0 ? (
      <>
        You are about to delete {deleteEvent.eventDetails.data?.displayTitle}.{' '}
        <strong>
          {deleteEvent.bookingCount} {deleteEvent.bookingCount === 1 ? 'user is' : 'users are'} booked on this
          event. The event and all its bookings will be permanently deleted.
        </strong>{' '}
        This cannot be undone.
      </>
    ) : (
      `Are you sure you want to delete ${deleteEvent.eventDetails.data?.displayTitle}? This cannot be undone.`
    )
  }
  buttonLabel={deleteEvent.bookingCount > 0 ? 'CONFIRM DELETE' : 'DELETE'}
  buttonDisable={deleteEvent.isDeleting}
  confirmOnClick={deleteEvent.confirmDelete}
  cancelOnClick={() => deleteEvent.setDeleteConfirmOpen(false)}
/>
```

Supporting changes:

- **Mutation with a parameter.** The React Query mutation takes a `force` flag and sends `force: 'true'` only when the event has bookings, so ordinary deletes are unaffected.
- **Error feedback.** Added an `onError` handler so a failed deletion shows an error to the admin instead of failing silently.
- **No double submits.** The confirm button is disabled while the request is pending.
- **Reusable dialog component.** Widened the shared `Dialog` / `ComplexDialog` `question` prop from `string` to `React.ReactNode`, so any dialog in the app can now include formatted content.

```ts
const adminDeleteEvent = async (pid: string | number, eventId: number, force: boolean) => {
  await Backend.request('DELETE', `/admin/${pid}/event/${eventId}`, force ? { force: 'true' } : {});
};
```

**Review iteration.** In review, the maintainer asked to keep the dialog styling the same for both cases and only make the booking warning bold. I made that change in a follow-up commit, which kept the UI consistent with the rest of the admin interface.

→ Full excerpt: [`code-samples/frontend/force_delete_event.tsx`](code-samples/frontend/force_delete_event.tsx)

### Testing

- Extended the table-driven Go test for `DeleteEvent` to cover **delete without force**, **delete with force** (with `?force=true` set on the mocked request) and **database error**. The mocked repository asserts the handler passes the correct `force` value.
- Built the backend with `go build ./...` and ran it in my local development environment.
- Manually tested forced deletion as an authenticated admin, and confirmed that the event, its bookings and its payment assignments were removed and that the deleted bookings appeared in the server log.

---

## Code review

Besides writing features, I review teammates' pull requests. For example, on a backend fix that validates ticket-type updates (`backend#1051`), I approved the change and pointed out an edge case: if the booking lookup failed because of a database error, the endpoint would still return `404 Not Found` rather than a server error. This was a minor point, but distinguishing "not found" from "something went wrong" matters for debugging and monitoring.

## Engineering practices

- **Issue-driven work:** each change starts from a GitHub issue and is linked to it from the pull request.
- **Feature branches:** named after the issue (`feature/<issue>-<description>`), keeping work isolated and traceable.
- **Clear pull requests:** a summary of what changed, plus how it was tested, including known limitations.
- **Peer review:** at least one approving review is required before merging, and review feedback is addressed in follow-up commits.
- **CI:** GitHub Actions runs the Go test suite and reports coverage on every backend PR. The frontend deploys a preview for every branch.

## What I learned

- **Designing safe destructive operations.** Defaulting to the safe path, requiring explicit opt-in, gating by role and wrapping everything in a transaction are small decisions that together prevent the worst outcomes.
- **Working through layered Go code.** Changing a function signature meant updating the handler, repository interface, implementation, mock and tests consistently.
- **Shipping full-stack features.** Owning both sides of an API change made it clear how backend contracts shape the frontend experience.
- **UX for irreversible actions.** Telling the user exactly what will happen (how many bookings, that it is permanent) matters more than visual alarm. Code review helped me find the right balance.

Possible next steps for this feature include moving from log-based recovery to a soft-delete or audit table, so that deleted bookings could be restored from within the admin interface.

---

## Confidentiality

This repository contains documentation and **selected excerpts of code that I authored**, shared with permission from THS International. The full platform source code, credentials, internal configuration and any user data remain private and are not included. Pull request and issue numbers refer to THS International's private repositories.

---

<sub>THS International Reception · KTH Royal Institute of Technology · Case study by Min Kumar Kshatri, 2026</sub>
