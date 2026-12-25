import { useMutation, useQueryClient } from '@tanstack/react-query';
import { resultsHistoryApi } from '../../../api/results-history';

const queryKey = ['results-history'];

// useHistoryUpdate saves what only the team knows; the server answers the new history, shown at once. A read
// already under way is dropped: it would put the old numbers back.
export function useHistoryUpdate() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: resultsHistoryApi.update,
    onMutate: () => client.cancelQueries({ queryKey }),
    onSuccess: (history) => client.setQueryData(queryKey, history),
  });
}
