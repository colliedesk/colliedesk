import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { timeReportApi } from '../../api/time-report';
import type { TeamDays } from './results-team-period';

// The report of the days, one read for the card and for the page that places it.
export function useTimeReport(days: TeamDays, enabled = true) {
  return useQuery({ queryKey: ['time-report', days.from, days.to], queryFn: () => timeReportApi.get(days.from, days.to), placeholderData: keepPreviousData, enabled });
}
