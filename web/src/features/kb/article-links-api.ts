import { z } from 'zod';
import { request } from '../../api/client';
import { articlePageSchema } from './kb-api';
import { articleQuery } from './knowledge-search';

// The published articles as the reply box links them: each with its address on the help center on (an id, or primary),
// or the reason a customer of it cannot open the article there. Loaded with the list, not with the inbox.
const linkedPageSchema = articlePageSchema.extend({
  items: z.array(articlePageSchema.shape.items.element.extend({ link: z.object({ url: z.string().nullable(), reason: z.string().nullable() }).optional() })),
});
export type LinkedArticle = z.infer<typeof linkedPageSchema>['items'][number];

export const articleLinksApi = {
  list: (q: string, on: string, signal?: AbortSignal) => {
    const filters = `${articleQuery({ q: q || undefined, status: 'published', sort: 'manual' })}&link_help_center_id=${on}`;
    return request(`/api/v1/kb/articles${filters}`, linkedPageSchema, { signal });
  },
};
