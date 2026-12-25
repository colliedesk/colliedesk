// Strings of the bar over selected conversations (bulk-action-bar.tsx): they load with it, not with the first screen, which has a size budget.
export const bulkActionMessages = {
  bulkActions: 'Bulk actions',
  selectedCount: (count: number, of: number) => `${count} of ${of} selected`,
  setStatus: 'Set status',
  assignTo: 'Assign to',
  noTagsToPick: 'No tags yet. Create one in the conversation details.',
  clearSelection: 'Clear selection',
  tellCustomers: 'Tell customers',
  tellCustomersTip: 'Customers in a chat whose channel has words for the new status are told',
  tellOrAskTip: 'Customers are told in their chat, or asked for a rating by email an hour later',
  resolveAndTellBulk: 'Resolve and tell customers',
  resolveQuietlyBulk: 'Resolve quietly',
  setStatusQuietly: 'Set status quietly',
};
