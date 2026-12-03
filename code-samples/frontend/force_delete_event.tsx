// Code excerpts from THS-International/frontend PR #2374
// "Add ability to force delete events"
// Author: Min Kumar Kshatri (RohanRM05), written with help from AI assistants
// (ChatGPT and Claude). Shared with the development team's approval.
//
// These are excerpts from several files in a private codebase and do not
// compile on their own. File paths are noted above each section.
//
// Each excerpt shows lines I wrote or changed in this PR. Some unchanged lines
// that were already in the codebase are kept around them for context.

// ---------------------------------------------------------------------------
// src/queries/admin-events/useEventDelete.ts — API call + React Query mutation
// ---------------------------------------------------------------------------

// With force=true the backend also deletes every booking on the event (admin only).
const adminDeleteEvent = async (pid: string | number, eventId: number, force: boolean) => {
  await Backend.request('DELETE', `/admin/${pid}/event/${eventId}`, force ? { force: 'true' } : {});
};

const useEventDelete = (id: string) => {
  // ...
  return useMutation({
    mutationFn: async (force: boolean = false) => {
      await adminDeleteEvent(projectId, parseInt(id, 10), force);
    },
    onSuccess: async () => {
      navigate(-1); // Go back to previous page
      feedback.openSuccess('Event deleted successfully');
    },
    onError: () => {
      feedback.openError('Could not delete the event');
    },
  });
};

// ---------------------------------------------------------------------------
// src/pages/admin/events/sub-pages/edit/hooks/useDeleteEvent.ts — page logic
// ---------------------------------------------------------------------------

const useDeleteEvent = (isCreationMode: boolean, id: string) => {
  const [deleteConfirmOpen, setDeleteConfirmOpen] = useState(false);
  const eventDetails = isCreationMode ? { data: undefined, isLoading: false, isError: false } : useGetEventDetails(id);

  const deleteEvent = useEventDelete(id);
  const bookingCount = eventDetails.data?.eventBookings.length ?? 0;

  const tryDeleteEvent = () => {
    setDeleteConfirmOpen(true);
  };

  const confirmDelete = () => {
    setDeleteConfirmOpen(false);
    // Bookings are removed together with the event when there are any.
    deleteEvent.mutate(bookingCount > 0);
  };

  return {
    deleteConfirmOpen,
    setDeleteConfirmOpen,
    eventDetails,
    bookingCount,
    isDeleting: deleteEvent.isPending,
    tryDeleteEvent,
    confirmDelete,
  };
};

// ---------------------------------------------------------------------------
// src/pages/admin/events/sub-pages/edit/containers/EventTools.tsx — dialog
// ---------------------------------------------------------------------------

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

// ---------------------------------------------------------------------------
// src/components/dialog/Dialog.tsx and ComplexDialog.tsx — shared component
// ---------------------------------------------------------------------------

interface Props {
  title?: string;
  question?: React.ReactNode; // was: string — now supports formatted content
  buttonLabel?: string;
  confirmOnClick?: () => void;
  cancelOnClick?: () => void;
  // ...
}
