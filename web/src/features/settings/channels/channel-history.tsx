import { useInfiniteQuery } from '@tanstack/react-query';
import { channelsApi } from '../../../api/channels';
import { formatDate } from '../../../lib/format-date';
import { messages } from '../../../messages';
import { channelsMessages as m } from './channels-messages';

// The history of every channel, or of one, and the line a page shows when it could not load: the channel pages
// and a type's own page (Settings → Help chat) share them.

export function LoadFailed({ onRetry }: { onRetry: () => void }) {
  return <p role="alert" className="error-copy">{m.loadFailed} <button type="button" className="link-action" onClick={onRetry}>{m.tryAgain}</button></p>;
}

export function History({ timezone, channelID }: { timezone: string; channelID?: string }) {
  const events = useInfiniteQuery({
    queryKey: ['channel-events', channelID ?? ''],
    queryFn: ({ pageParam }) => channelsApi.events(channelID, pageParam || undefined),
    initialPageParam: '',
    getNextPageParam: (page) => page.next_cursor ?? undefined,
  });
  const items = events.data?.pages.flatMap((page) => page.items) ?? [];
  return <>
    <section className="panel" aria-label={m.historyHeading}>
      {events.isError ? <LoadFailed onRetry={() => void events.refetch()} />
        : !events.data ? <div className="ch-loading" aria-busy="true" />
          : items.length === 0 ? <p className="ch-empty-copy muted-copy">{m.historyEmpty}</p>
            : <ul className="ch-history">{items.map((event) => <li key={event.id}><time dateTime={event.at}>{formatDate(event.at, timezone)}</time>
                <span><b>{event.actor.name ?? event.actor.token_label ?? m.someone}</b>{event.actor.name && event.actor.token_label ? m.viaToken(event.actor.token_label) : ''} {m.event(event)}</span></li>)}</ul>}
    </section>
    {events.hasNextPage && <span className="button-row"><button type="button" disabled={events.isFetchingNextPage} onClick={() => void events.fetchNextPage()}>
      {events.isFetchingNextPage ? messages.loading : m.showMore}</button></span>}
    <p className="help">{m.historyHelp}</p>
  </>;
}
