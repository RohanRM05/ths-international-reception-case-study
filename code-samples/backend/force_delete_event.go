// Code excerpts from THS-International/backend PR #1050
// "Add admin force deletion for events with bookings"
// Author: Min Kumar Kshatri (RohanRM05), written with help from AI assistants
// (ChatGPT and Claude). Shared with the development team's approval.
//
// These are excerpts from several files in a private codebase and do not
// compile on their own. File paths are noted above each section.
//
// Each excerpt shows lines I wrote or changed in this PR. Some unchanged lines
// that were already in the codebase are kept around them for context.

// ---------------------------------------------------------------------------
// src/handlers/util.go — role check applied only to forced deletes
// ---------------------------------------------------------------------------

func forceAdminAccess(h echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		if c.QueryParam("force") == "true" {
			return adminAccess(h)(c)
		}
		return h(c)
	}
}

// ---------------------------------------------------------------------------
// src/handlers/admin.go — route registration
// ---------------------------------------------------------------------------

adminGroup.DELETE("/:projectID/event/:eventID", forceAdminAccess(event.DeleteEvent))

// ---------------------------------------------------------------------------
// src/api/event/delete_event.go — HTTP handler
// ---------------------------------------------------------------------------

// @Router /admin/{projectIO}/event/{eventIO} [delete]
func (e *event) DeleteEvent(c echo.Context) error {
	pack := c.(*api.EndpointPackage)

	force := c.QueryParam("force") == "true"

	err := e.deleteRepository.Event(pack.Params["eventID"], force)
	if err != nil {
		return utils.CustomEndpointError(
			http.StatusMethodNotAllowed,
			"Can not delete this event",
			err,
		)
	}

	return c.JSON(http.StatusOK, echo.Map{
		"data": echo.Map{"deleted": true},
	})
}

// ---------------------------------------------------------------------------
// src/repository/delete/service.go — repository interface
// ---------------------------------------------------------------------------

type Repository interface {
	// ...
	Event(eventID int64, force bool) error
	// ...
}

func (r *repository) Event(eventID int64, force bool) error {
	return delete.Event(r.db, eventID, force)
}

// ---------------------------------------------------------------------------
// src/db/delete/event.go — transactional deletion
// ---------------------------------------------------------------------------

// Event deletes an event with id eventID.
// If force is false, events with bookings cannot be deleted.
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
		log.Printf(
			"Force deleted booking %d from event %d (account: %d, paid: %t, attending: %t)",
			ticket.BookingId,
			eventID,
			ticket.AccountId,
			// ... (some logged fields omitted from this excerpt)
			ticket.IsPaid,
			ticket.IsAttending,
		)
	}

	return nil
}

// ---------------------------------------------------------------------------
// src/db/queries.go — new prepared statements
// ---------------------------------------------------------------------------

{K: "admin/event/deleteBookingPaymentAssignments", V: "DELETE FROM booking_payment_assignment WHERE booking_id IN (SELECT booking_id FROM booking WHERE event_id=$1);"},
{K: "admin/event/deleteBookings", V: "DELETE FROM booking WHERE event_id=$1;"},

// ---------------------------------------------------------------------------
// src/api/event/delete_event_test.go — table-driven tests with gomock
// ---------------------------------------------------------------------------

func TestDeleteEvent(t *testing.T) {
	tests := []struct {
		name           string
		force          bool
		deleteResponse error
		predicate      func(error) bool
	}{
		{
			name:           "Delete without force",
			force:          false,
			deleteResponse: nil,
			predicate:      func(err error) bool { return err == nil },
		},
		{
			name:           "Delete with force",
			force:          true,
			deleteResponse: nil,
			predicate:      func(err error) bool { return err == nil },
		},
		{
			name:           "Database error",
			force:          false,
			deleteResponse: errors.New("test"),
			predicate:      func(err error) bool { return err != nil },
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			// ...
			mockContext := testutils.AdminContext("")
			mockContext.Params["eventID"] = 123

			if tt.force {
				req := mockContext.Request()
				query := url.Values{}
				query.Set("force", "true")
				req.URL.RawQuery = query.Encode()
				mockContext.SetRequest(req)
			}

			mockRepository.EXPECT().
				Event(int64(123), tt.force).
				Return(tt.deleteResponse).
				Times(1)

			// ...
		})
	}
}
