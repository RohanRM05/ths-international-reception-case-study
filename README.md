# THS International Reception — Software Development Case Study

**Min Kumar Kshatri** · IT Manager, THS International Reception at KTH Royal Institute of Technology

*This case study was written by me, Min Kumar Kshatri, together with Claude (Anthropic).*

![Go](https://img.shields.io/badge/Go-00ADD8?logo=go&logoColor=white)
![TypeScript](https://img.shields.io/badge/TypeScript-3178C6?logo=typescript&logoColor=white)
![React](https://img.shields.io/badge/React-20232A?logo=react&logoColor=61DAFB)
![PostgreSQL](https://img.shields.io/badge/PostgreSQL-4169E1?logo=postgresql&logoColor=white)
![Docker](https://img.shields.io/badge/Docker-2496ED?logo=docker&logoColor=white)

---

## At a glance

| | |
| --- | --- |
| **Organisation** | THS International Reception, the student group that welcomes international students to KTH |
| **My role** | IT Manager in a small student development team |
| **What I built** | A safer way for admins to delete events that people have already booked |
| **Scope** | Full stack: server (Go), website admin panel (React / TypeScript) and database (PostgreSQL) |
| **Status** | Both parts are submitted as pull requests and going through team code review |
| **How I worked** | Issue → own branch → code with AI assistance → testing → pull request → peer review |

---

## The problem

THS International Reception runs a website where international students book places at welcome events, and where organisers manage those events.

Organisers had no way to delete an event once anyone had booked it. If an event was cancelled or created by mistake, they first had to remove every booked student by hand, one at a time. This was slow and easy to get wrong.

## What I built

Admins can now delete an event even if people are booked on it, with safety checks built in:

- **A clear warning first.** Before anything is deleted, the admin sees how many students are booked and that the deletion is permanent. They have to press **CONFIRM DELETE**.
- **Only admins can do it.** Regular organisers still cannot delete events that have bookings.
- **All or nothing.** The event, its bookings and their payment links are removed together. If anything fails halfway, nothing is deleted, so the data never ends up half-broken.
- **Payment history is kept.** Payment records stay in place for accounting. Only the link between a booking and its payment is removed.
- **A record of what was deleted.** Deleted bookings are written to the server log, so the team can trace what happened.
- **Normal deletion is unchanged.** The new behaviour only applies when it is explicitly requested, so nothing else in the system behaves differently.

## How I used AI

I want to be open about this: **I did not write this code entirely on my own.** I used AI assistants, mainly **ChatGPT (GPT-6 Luna)** and **Claude (Opus 5.5)**, throughout the work.

Before this project I had never worked with a codebase or database of this size, and Go was new to me. I used AI to:

- understand how the existing code was structured and where my change needed to go
- learn Go concepts and patterns as I came across them
- draft and improve parts of the code
- think through edge cases and how to test them

AI did not replace my own work. I chose what to build and how, read and adjusted the code, tested it myself, and took responsibility for it when it went through review by the team. I am still building my understanding of Go and large databases, and using AI as a learning tool has helped me move faster while doing that.

This case study itself was also written by me together with Claude.

## Working in a team

- **Task tracking:** every change starts from a GitHub issue and is linked back to it.
- **Separate branches:** I work on my own branch so my changes never affect the main code until they are approved.
- **Code review:** at least one teammate has to approve each change. On the website part, a reviewer asked me to keep the warning dialog's style consistent with the rest of the admin panel and only make the warning text bold. I updated it in a follow-up commit.
- **Reviewing others:** I also review teammates' work. On one change, I approved it and pointed out a small case where a database error would be reported to the user as "not found", which could make problems harder to track down.
- **Automated checks:** each change automatically runs the test suite, and every website change gets its own preview version.

## What I learned

- **How to make risky actions safe:** safe defaults, clear warnings, permission checks and all-or-nothing database changes.
- **How a full-stack feature fits together:** a change on the server affects the database, the tests and the website, and all of them have to stay in sync.
- **How to work in an existing codebase:** reading code I didn't write, following the team's conventions and responding to review feedback.
- **How to learn with AI responsibly:** using it to understand and speed up my work, while still testing and checking everything myself.

---

## Technical details (for engineers)

<details>
<summary><b>Click to expand: design, code excerpts and tests</b></summary>

> **About the code excerpts:** all code shown here comes from my two pull requests and shows lines I wrote or changed (with AI help, as described above). Some unchanged lines that were already in the codebase are kept around my changes so the excerpts make sense.

### Stack

| Area | Technologies |
| --- | --- |
| Server | Go, Echo, sqlx |
| Website | React, TypeScript, TanStack React Query |
| Database | PostgreSQL |
| Testing | Go `testing`, testify, gomock |
| Tooling | Docker, Docker Compose, GitHub Actions |

### Request flow

The existing delete request gets an opt-in `force` option. Without it, behaviour is unchanged.

```mermaid
sequenceDiagram
    actor Admin
    participant UI as Admin panel (React)
    participant API as Server (Go)
    participant DB as Database (PostgreSQL)

    Admin->>UI: Click "Delete event"
    UI->>UI: Event has bookings → show warning
    Admin->>UI: CONFIRM DELETE
    UI->>API: Delete request with force=true
    API->>API: Check that the user is an Admin
    API->>DB: Start transaction
    API->>DB: Remove payment links, bookings, then the event
    API->>DB: Commit
    API->>API: Log the deleted bookings
    API-->>UI: Success
    UI-->>Admin: "Event deleted successfully"
```

### Server (Go)

A small wrapper adds the Admin check only for forced deletes:

```go
func forceAdminAccess(h echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		if c.QueryParam("force") == "true" {
			return adminAccess(h)(c)
		}
		return h(c)
	}
}
```

All deletes happen inside one database transaction, in dependency order:

```go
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
```

Deleted bookings are logged only after the transaction succeeds, so the log never describes a deletion that was rolled back.

### Website (React / TypeScript)

The confirmation dialog adapts to whether the event has bookings:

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

I also added an error message when deletion fails, disabled the button while the request is running, and widened the shared dialog component so it can show formatted text.

### Tests

- Extended the table-driven Go test for the delete endpoint to cover: delete without `force`, delete with `force`, and a database error. A mocked repository checks that the correct `force` value is passed through.
- Built the server with `go build ./...` and tested forced deletion manually as a logged-in admin in my local environment, checking that the event, bookings and payment links were removed and that the log entries appeared.

### More code

- [`code-samples/backend/force_delete_event.go`](code-samples/backend/force_delete_event.go)
- [`code-samples/frontend/force_delete_event.tsx`](code-samples/frontend/force_delete_event.tsx)

</details>

---

## Permission and confidentiality

The code shown here is code I wrote (with the AI assistance described above) for THS International Reception. Before publishing, I checked with the THS International development team, who confirmed that contributors keep ownership of the code they write and may share it.

This repository contains **no** student data, credentials, API keys or internal configuration. The rest of the platform's source code remains private.

---

<sub>Case study written by Min Kumar Kshatri together with Claude (Anthropic) · THS International Reception, KTH · 2026</sub>
