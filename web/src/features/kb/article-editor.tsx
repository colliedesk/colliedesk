import { useCallback, useDeferredValue, useEffect, useId, useMemo, useRef, useState, useSyncExternalStore } from 'react';
import type { KeyboardEvent } from 'react';
import { useQueries, useQuery, useQueryClient } from '@tanstack/react-query';
import { useBlocker, useNavigate } from '@tanstack/react-router';
import { api, ChangedElsewhereError, InvalidRequestError } from '../../api/client';
import { useCreateAction } from '../../api/use-create';
import { messages } from '../../messages';
import { savedReplyMessages } from '../settings/saved-reply-messages';
import { HelpTip } from '../../ui/help-tip';
import { Part, PartUnavailable } from '../../ui/lazy-part';
import { SavedReplyHistory } from '../settings/saved-reply-panels';
import { ArticleTranslationsBox } from './article-translations';
import { ArticleConflictsBox } from './article-conflicts';
import { conflictsMessages } from './conflicts-messages';
import { ArticleVotesBox } from './article-votes';
import { ArticleStatsBox } from './article-stats';
import { ArticleAIBox, ArticleAINote } from './article-ai';
import { ArticleVisibilityBox } from './article-visibility';
import { ArticleAuthorBox } from './article-author';
import { ArticleTagsField, sameTags } from './article-tags-field';
import { ArticleAttachments } from './article-attachments';
import { useImageAnnotation } from './article-annotate';
import { ArticleDraftBar, draftMessages, editable } from './article-draft';
import { sameBody, storedAs, useArticleAutosave } from './article-autosave';
import { ConflictCompare } from './conflict-compare';
import { unsavedKey } from './unsaved-store';
import { ArticleReviewBox, useTextApproval } from './article-review';
import { ArticleSourcesBox } from './article-sources';
import type { EditorHandle, UploadHooks, ViewMode } from './editor/editor-types';
import { editorPart, preloadEditor, visualPart } from './editor-part';
import { EditorKindSwitch, useEditorKind } from './editor-choice';
import { kbApi } from './kb-api';
import type { KBArticle, KBArticleStatus, KBArticleVersion, KBAttachment, KBVisibility } from './kb-api';
import { kbMessages } from './kb-messages';
import { CollectionsField, withHome } from './collections-field';
import { buildTree, flatten, reason } from './kb-tree';
import { KBDialog, KBMenu, usePhone } from './kb-ui';
import type { MenuItem } from './kb-ui';
import { Icon } from './editor/icons';
import { useRefreshKB } from './knowledge-page';
import { MarkdownPreview, videoIds } from './markdown-preview';
import type { PreviewVideo } from './markdown-preview';
import { mediaApi, updateFields } from './media-api';
import type { KBMediaDetails } from './media-api';
import { embedFor } from './media-grid';
import { baseName, fileProblem, kindOf, uploadVideo } from './media-uploads';
import { addPoster } from './video-poster';
import { InsertTemplateMenu, useTemplateStart } from './article-template';
import { reviewMessages as r } from './review-messages';
import { teamLink, teamRel } from './team-link';
import { sessionFetch } from '../../api/session-fetch';

// The limits the server checks (server/internal/domain/kb.go), counted in characters like the server.
export const maxTitle = 300;
// maxSEOTitle and maxSEODescription are the server's limits on an article's search title and meta description.
export const maxSEOTitle = 120;
export const maxSEODescription = 320;
export const maxBody = 100000;

// characters counts what a person sees as characters (Unicode code points), as the server does; a
// string's length counts UTF-16 units, so an emoji would count twice.
export const characters = (text: string) => [...text].length;

interface Draft {
  title: string;
  slug: string;
  body: string;
  collection_id: string;
  // extras are the other collections the help center lists it in, besides its home collection_id.
  extras: string[];
  seo_title: string;
  seo_description: string;
  // show_contents lists the article's headings as On this page, in every language.
  show_contents: boolean;
  // tags are saved with the text; a published article's wait with its other unpublished changes.
  tags: string[];
}

const draftOf = (article: KBArticle): Draft => ({ title: article.title, slug: article.slug, body: article.body_md, collection_id: article.collection_id,
  extras: article.collection_ids.slice(1), seo_title: article.seo_title, seo_description: article.seo_description,
  show_contents: article.show_contents, tags: article.tags });
const sameList = (a: string[], b: string[]) => a.length === b.length && a.every((id, at) => id === b[at]);
// listChange is how a save places the article: nothing when it stays, collection_id for a move that leaves the
// other collections as the server keeps them, else collection_ids with the home first.
const listChange = (form: Draft, of: KBArticle) => {
  const kept = withHome({ home: of.collection_id, extras: of.collection_ids.slice(1) }, form.collection_id).extras;
  if (!sameList(form.extras, kept)) return { collection_ids: [form.collection_id, ...form.extras] };
  return form.collection_id !== of.collection_id ? { collection_id: form.collection_id } : {};
};
// seoMessages are the search fields' strings; they live with the editor's own chunk, not the first bundle.
const seoMessages = {
  searchEngines: 'Search engines',
  seoTitle: 'Search title',
  seoDescription: 'Meta description',
  seoHelp: 'What search engines show for this article.',
  seoTip: 'Left empty, the title and the start of the text are used.',
};
// contentsMessages are the On this page switch's strings, kept with the editor's chunk like seoMessages.
const contentsMessages = {
  heading: 'On this page',
  show: 'Show On this page',
  help: 'Lists the headings of an article with 3 or more.',
};
// seoValue is a search field as the server stores it: on one line, runs of spaces as one, trimmed.
const seoValue = (text: string) => text.trim().split(/\s+/).filter(Boolean).join(' ');

// ArticleRoute opens an article in the editor, or a new one (in collectionId when given), started from
// templateId ('none' for blank) or else from the collection's default template.
export function ArticleRoute({ articleId, collectionId, templateId }: { articleId?: string; collectionId?: string; templateId?: string }) {
  const me = useQuery({ queryKey: ['me'], queryFn: api.me });
  // The chunk of the editor this member writes in loads alongside the article, not after it.
  const choice = me.data ? me.data.kb_editor : undefined;
  useEffect(() => preloadEditor(choice), [choice]);
  const collections = useQuery({ queryKey: ['kb-collections'], queryFn: kbApi.collections });
  const article = useQuery({ queryKey: ['kb-article', articleId], queryFn: () => kbApi.article(articleId ?? ''), enabled: articleId !== undefined, retry: false });
  const items = collections.data?.items ?? [];
  const known = collectionId && items.some((item) => item.id === collectionId) ? collectionId : undefined;
  const defaultCollection = known ?? (items.length === 1 ? items[0].id : '');
  const start = useTemplateStart(articleId || collections.isPending ? 'none' : templateId,
    items.find((item) => item.id === defaultCollection)?.default_template_id);
  const back = <BackLink />;
  // The signed-in person names where unsaved text is kept on this device, so the editor waits for them too.
  if ((articleId && article.isPending) || me.isPending || collections.isPending || start.pending) {
    return <main className="kb-frame kb-editor-page">{back}<p role="status" className="empty-copy">{messages.loading}</p></main>;
  }
  if (articleId && !article.data) {
    const missing = article.error instanceof Error && article.error.message === 'API 404';
    return <main className="kb-frame kb-editor-page">{back}<p role="alert" className="error-copy">{missing ? kbMessages.articleNotFound : kbMessages.articleLoadFailed}</p></main>;
  }
  if (article.data?.deleted_at) {
    return <main className="kb-frame kb-editor-page">{back}<p role="status" className="warning-note">{kbMessages.articleInTrash}</p></main>;
  }
  return <ArticleEditor article={article.data} collections={items} defaultCollection={defaultCollection}
    timezone={me.data?.timezone ?? 'UTC'} workspaceId={me.data?.workspace.id} agentId={me.data?.agent.id} collectionsFailed={collections.isError} startBody={start.body} startNotice={start.notice} />;
}

function BackLink() {
  return <a className="kb-back" href="/knowledge"><Icon name="chevronLeft" />{kbMessages.backToList}</a>;
}

// Side by side needs a wide window: the text and the preview each get half of the column left of the settings.
const wideQuery = '(min-width: 1180px)';
const subscribeWide = (change: () => void) => {
  const query = window.matchMedia?.(wideQuery);
  query?.addEventListener('change', change);
  return () => query?.removeEventListener('change', change);
};
const isWide = () => window.matchMedia?.(wideQuery).matches ?? false;
// A longer article opens in Write even in a wide window: drawing its preview takes a long task (around 200 ms
// for 100,000 characters on a slow computer) after every pause in typing. Side by side is a click away.
export const splitLimit = 20000;

interface ArticleEditorProps {
  article?: KBArticle;
  collections: Parameters<typeof buildTree>[0];
  defaultCollection: string;
  timezone: string;
  // workspaceId and agentId name this person's unsaved text on the device; without them none is kept.
  workspaceId?: string;
  agentId?: string;
  collectionsFailed?: boolean;
  // startBody is a new article's text from its template; startNotice says why it starts blank instead.
  startBody?: string;
  startNotice?: string;
}

export function ArticleEditor({ article, collections, defaultCollection, timezone, workspaceId, agentId, collectionsFailed, startBody = '', startNotice }: ArticleEditorProps) {
  const id = useId();
  const client = useQueryClient();
  const navigate = useNavigate();
  const refresh = useRefreshKB();
  const tree = useMemo(() => flatten(buildTree(collections)), [collections]);
  // raw is the article as the server last answered; base is it as the editor shows and saves it: with unpublished
  // changes, those (editable). Every save, restore and delete sends base's updated_at.
  const [raw, setBase] = useState(article);
  const base = useMemo(() => raw && editable(raw), [raw]);
  // rawNow is the newest answer at once, before the page renders it: an autosave or the list of files may have
  // moved updated_at since.
  const rawNow = useRef(raw);
  rawNow.current = raw;
  const [draft, setDraft] = useState<Draft>(() => (article ? draftOf(editable(article)) : { title: '', slug: '', body: startBody, collection_id: defaultCollection, extras: [], seo_title: '', seo_description: '', show_contents: true, tags: [] }));
  // Who can see a new article, sent when it is created; a saved one changes it at once (ArticleVisibilityBox).
  const [newVisibility, setNewVisibility] = useState<KBVisibility>('everyone');
  const wide = useSyncExternalStore(subscribeWide, isWide);
  const [chosen, setMode] = useState<ViewMode>(() => (isWide() && (!article || characters(article.body_md) <= splitLimit) ? 'split' : 'edit'));
  // The visual editor shows the article as it reads, so only the Markdown source has a side-by-side preview.
  const [kind, setKind] = useEditorKind();
  const mode: ViewMode = chosen === 'split' && (!wide || kind === 'visual') ? 'edit' : chosen;
  const modes: ViewMode[] = wide && kind === 'markdown' ? ['edit', 'split', 'preview'] : ['edit', 'preview'];
  const [handle, setHandle] = useState<EditorHandle>();
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string>();
  const [conflict, setConflict] = useState(false);
  const [savedOnce, setSavedOnce] = useState(false);
  const [historyOpen, setHistoryOpen] = useState(false);
  const [notice, setNotice] = useState('');
  const [imageProblems, setImageProblems] = useState<string[]>([]);
  const set = (change: Partial<Draft>) => { setSavedOnce(false); setDraft((current) => ({ ...current, ...change })); };
  // sameBody (article-autosave.tsx): a text that differs from the stored one only in its line endings (an import or
  // an API client wrote \r\n) is the article's own text, not an edit.
  const isDirty = (form: Draft) => (base
    // Compared as save() sends them: title and address name trimmed, and an emptied address name is not
    // a change (the server keeps the old one), so a form is never dirty with nothing to send.
    ? form.title.trim() !== base.title || (form.slug.trim() !== '' && form.slug.trim() !== base.slug) || !sameBody(form.body, base) || Object.keys(listChange(form, base)).length > 0
      || seoValue(form.seo_title) !== base.seo_title || seoValue(form.seo_description) !== base.seo_description || form.show_contents !== base.show_contents || !sameTags(form.tags, base.tags)
    // A new article's text is unchanged while it is still its template's.
    : form.title.trim() !== '' || (form.body.trim() !== '' && form.body !== startBody) || form.tags.length > 0);
  const dirty = isDirty(draft);
  // bodyNow reads the editor at once: it tells the page of typing a moment after it stops.
  const bodyNow = () => handle?.markdown() ?? draft.body;
  // A person leaving with unsaved text is asked first; a save that moves on (a new article, a delete) is not.
  const leaving = useRef(false);
  const unsaved = useRef(() => dirty);
  unsaved.current = () => isDirty({ ...draft, body: bodyNow() });
  useBlocker({
    shouldBlockFn: () => !leaving.current && unsaved.current() && !window.confirm(kbMessages.leaveUnsaved),
    enableBeforeUnload: () => !leaving.current && unsaved.current(),
  });
  const titleLength = characters(draft.title);
  const bodyLength = characters(draft.body);
  const tooLong = bodyLength > maxBody;
  // Images still uploading hold a placeholder in the text; saving waits for them so it is never stored.
  const [uploading, setUploading] = useState(0);
  const seoTitleLength = characters(seoValue(draft.seo_title));
  const seoDescriptionLength = characters(seoValue(draft.seo_description));
  const invalid = !draft.title.trim() || titleLength > maxTitle || tooLong || !draft.collection_id || uploading > 0
    || seoTitleLength > maxSEOTitle || seoDescriptionLength > maxSEODescription;
  // theirs is the newer copy a save met, shown beside the form's text until the person picks one.
  const [theirs, setTheirs] = useState<{ title: string; body: string }>();
  const changedElsewhere = () => {
    setConflict(true);
    const of = rawNow.current;
    if (of) kbApi.article(of.id).then((fresh) => { const text = editable(fresh); setTheirs({ title: text.title, body: text.body_md }); }, () => undefined);
  };
  const autosave = useArticleAutosave({
    key: base && workspaceId && agentId ? unsavedKey(workspaceId, agentId, base.id) : undefined,
    article: raw, text: { title: draft.title, body: draft.body }, dirty, timezone,
    current: () => rawNow.current,
    read: () => ({ title: draft.title, body: bodyNow() }),
    blocked: () => busy || saving.current || conflict || uploading > 0 || (handle?.uploading() ?? false) || titleLength > maxTitle || characters(bodyNow()) > maxBody,
    onSaved: (updated) => {
      rawNow.current = updated;
      setBase(updated);
      client.setQueryData(['kb-article', updated.id], updated);
    },
    onConflict: changedElsewhere,
    onProblem: setProblem,
    onRestore: (text) => { set({ title: text.title, body: text.body }); handle?.load(text.body); },
  });

  // Set from the press until the answer: clicks that land before the button turns disabled save nothing.
  const saving = useRef(false);
  // A new article retried after a failure is sent under the same key, so the server stores it once.
  const createArticle = useCreateAction((value: Parameters<typeof kbApi.createArticle>[0], key: string) => kbApi.createArticle(value, key));
  const save = async (status?: KBArticleStatus, over?: KBArticle) => {
    const body = bodyNow();
    const sent = body === draft.body ? draft : { ...draft, body };
    // Typing not yet on the counter is now; a text over the limit shows there and is not sent.
    if (sent !== draft) setDraft(sent);
    if (busy || saving.current || invalid || characters(body) > maxBody) return;
    saving.current = true;
    setBusy(true);
    setProblem(undefined);
    try {
      const autosaving = autosave.settle();
      if (autosaving) await autosaving;
      const current = over ? editable(over) : rawNow.current && editable(rawNow.current);
      if (!current) {
        const value = { ...(sent.extras.length > 0 ? { collection_ids: [sent.collection_id, ...sent.extras] } : { collection_id: sent.collection_id }), title: sent.title.trim(), body_md: sent.body, status: status ?? 'draft',
          ...(seoValue(sent.seo_title) ? { seo_title: seoValue(sent.seo_title) } : {}),
          ...(seoValue(sent.seo_description) ? { seo_description: seoValue(sent.seo_description) } : {}),
          ...(sent.show_contents ? {} : { show_contents: false }),
          ...(sent.tags.length > 0 ? { tags: sent.tags } : {}),
          ...(newVisibility === 'everyone' ? {} : { visibility: newVisibility }) } as const;
        const created = await createArticle.run(value);
        client.setQueryData(['kb-article', created.id], created);
        void refresh();
        leaving.current = true;
        await navigate({ to: '/knowledge/articles/$articleId', params: { articleId: created.id }, replace: true });
        return;
      }
      const change = {
        ...(sent.title.trim() !== current.title ? { title: sent.title.trim() } : {}),
        ...(sent.slug.trim() && sent.slug.trim() !== current.slug ? { slug: sent.slug.trim() } : {}),
        ...(!sameBody(sent.body, current) ? { body_md: sent.body } : {}),
        ...listChange(sent, current),
        ...(status && status !== current.status ? { status } : {}),
        ...(seoValue(sent.seo_title) !== current.seo_title ? { seo_title: seoValue(sent.seo_title) } : {}),
        ...(seoValue(sent.seo_description) !== current.seo_description ? { seo_description: seoValue(sent.seo_description) } : {}),
        ...(sent.show_contents !== current.show_contents ? { show_contents: sent.show_contents } : {}),
        ...(!sameTags(sent.tags, current.tags) ? { tags: sent.tags } : {}),
      };
      // Text an autosave stored has no version yet: Save sends it again, and the server adds the version.
      if (Object.keys(change).length === 0 && autosave.pending) Object.assign(change, { body_md: sent.body });
      // Nothing changed (Ctrl+S on a saved article): there is nothing to ask the server.
      if (Object.keys(change).length === 0) return;
      const updated = await kbApi.updateArticle(current.id, { updated_at: current.updated_at, ...change });
      storedAs(updated, sent.body);
      rawNow.current = updated;
      setBase(updated);
      // The server may write the title or address name its own way; text typed during the save stays.
      setDraft((now) => (now === sent ? { ...draftOf(editable(updated)), body: sent.body } : now));
      client.setQueryData(['kb-article', updated.id], updated);
      setConflict(false);
      setTheirs(undefined);
      setSavedOnce(true);
      autosave.saved(updated.updated_at);
      setNotice(status === 'published' ? kbMessages.statusPublished : status === 'draft' ? kbMessages.statusDraft : kbMessages.saved);
      void refresh();
    } catch (error) {
      if (error instanceof ChangedElsewhereError) changedElsewhere();
      else setProblem(reason(error, kbMessages.articleActionFailed));
    } finally {
      saving.current = false;
      setBusy(false);
    }
  };
  // Their version replaces this form only when the person asks; keeping mine saves it over theirs, which
  // stays in the history.
  const latest = async () => {
    if (!base) return undefined;
    try {
      const fresh = await kbApi.article(base.id);
      setBase(fresh);
      return fresh;
    } catch (error) {
      setProblem(reason(error, kbMessages.articleLoadFailed));
      return undefined;
    }
  };
  // show puts an article's text on screen, in the form and in the editor.
  const show = (shown: KBArticle) => {
    const text = editable(shown);
    setDraft(draftOf(text));
    handle?.load(text.body_md);
  };
  const loadTheirs = async () => {
    const fresh = await latest();
    if (!fresh) return;
    show(fresh);
    setConflict(false);
    setTheirs(undefined);
  };
  const keepMine = async () => {
    const fresh = await latest();
    if (fresh) await save(undefined, fresh);
  };
  const remove = async () => {
    if (!base) return;
    setBusy(true);
    setProblem(undefined);
    try {
      await kbApi.deleteArticle(base.id, base.updated_at);
      void refresh();
      leaving.current = true;
      await navigate({ to: '/knowledge' });
    } catch (error) {
      if (error instanceof ChangedElsewhereError) changedElsewhere();
      else setProblem(reason(error, kbMessages.articleActionFailed));
      setDeleting(false);
      setBusy(false);
    }
  };

  // Images are checked before any upload: a wrong type or a file over 5 MB is refused with a reason. The editor
  // holds an uploading image's place on screen only, never in the text, and puts the image in as a paragraph of
  // its own: right after a table row or inside a line, Markdown would read it as part of the table or the text.
  // A video goes up in parts (media-uploads.ts); leaving the page cancels the ones still going, so they
  // hold none of the workspace's three uploads in progress.
  // The videos waiting their turn stop too: one signal for the editor, made by the effect (so a second run of
  // it, as in development, gets a fresh one) and aborted when it goes.
  const videoUploads = useRef(new Set<{ id?: string }>());
  const videoTurn = useRef<Promise<void>>(Promise.resolve());
  const videoSignal = useRef(new AbortController().signal);
  useEffect(() => {
    const uploads = videoUploads.current;
    let controller = new AbortController();
    videoSignal.current = controller.signal;
    const leave = () => {
      controller.abort();
      for (const session of uploads) cancelVideoUpload(session);
      uploads.clear();
    };
    // A page the browser kept and shows again (Back) uploads again with a fresh signal.
    const back = (event: PageTransitionEvent) => {
      if (!event.persisted) return;
      controller = new AbortController();
      videoSignal.current = controller.signal;
    };
    window.addEventListener('pagehide', leave);
    window.addEventListener('pageshow', back);
    return () => { window.removeEventListener('pagehide', leave); window.removeEventListener('pageshow', back); leave(); };
  }, []);
  // The Attachments strip takes the files pasted or dropped into the text: an article lists them under it.
  const attachIn = useRef<(files: File[]) => void>(undefined);
  // An image at a web address is the same paste while its address is: the abort signal does not name it.
  const importImage = useCreateAction(({ url, signal }: { url: string; signal?: AbortSignal }, key: string) => mediaApi.importImage({ url }, key, signal));
  const imageHooks = useMemo<UploadHooks>(() => ({
    accept: (all) => {
      const problems: string[] = [];
      const listed = all.filter((file) => kindOf(file) === 'file');
      if (listed.length > 0) attachIn.current?.(listed);
      const files = all.filter((file) => kindOf(file) !== 'file');
      const accepted = files.filter((file) => {
        const problem = fileProblem(file);
        if (problem === 'type') problems.push(kbMessages.imageType(file.name));
        if (problem === 'size') problems.push(kindOf(file) === 'video' ? kbMessages.videoTooLarge(file.name) : kbMessages.imageTooLarge(file.name));
        return !problem;
      });
      setImageProblems(problems);
      return accepted;
    },
    upload: async (file, progress, cancelled) => {
      // The name the library shows is the file's; a pasted image without one is "image".
      if (kindOf(file) === 'image') return { snippet: `![${altText(file.name)}](${(await mediaApi.uploadImage(file, baseName(file.name) || 'image', false)).url})` };
      const session: { id?: string } = {};
      // Either the editor going away or the person's Cancel stops it.
      const both = new AbortController();
      for (const signal of [videoSignal.current, cancelled]) {
        if (signal.aborted) both.abort();
        else signal.addEventListener('abort', () => both.abort(), { once: true });
      }
      const signal = both.signal;
      videoUploads.current.add(session);
      // One video at a time, in the order they came: a workspace has three uploads in progress at most.
      const turn = videoTurn.current.then(() => (signal.aborted ? undefined
        : uploadVideo(file, { keep: false, signal, session, onProgress: (sent) => progress(sent / file.size) })));
      videoTurn.current = turn.then(() => undefined, () => undefined);
      try {
        const item = await turn;
        if (!item) throw new DOMException('Cancelled', 'AbortError');
        // The text gets the video at once; its poster, drawn from the file, follows on its own (video-poster.ts).
        void addPoster(file, item);
        return { snippet: embedFor(item) };
      } catch (error) {
        // The editor cannot resume an upload: a failed or cancelled one is thrown away, so it holds none of the
        // workspace's three.
        cancelVideoUpload(session);
        throw error;
      } finally {
        videoUploads.current.delete(session);
      }
    },
    // An image pasted with copied text: the server fetches one at a web address; one the browser holds
    // (data:, blob:) goes up like a dropped file.
    store: async (src, signal) => {
      if (/^https?:/i.test(src)) return (await importImage.run({ url: src, signal })).url;
      const blob = await (await fetch(src, { signal })).blob();
      const file = new File([blob], 'image', { type: blob.type });
      const problem = kindOf(file) === 'image' ? fileProblem(file) : 'type';
      if (problem) throw new InvalidRequestError(problem === 'size' ? kbMessages.imageTooLarge('image') : kbMessages.imageType('image'));
      return (await mediaApi.uploadImage(file, 'image', false)).url;
    },
    onStart: () => setUploading((count) => count + 1),
    onDone: (file) => { setUploading((count) => count - 1); setNotice(kbMessages.imageUploaded(file.name)); },
    onError: (file, error) => {
      setUploading((count) => count - 1);
      // A cancel is no problem to report.
      if (error instanceof DOMException && error.name === 'AbortError') return;
      setImageProblems((current) => [...current, reason(error, kbMessages.imageFailed(file.name))]);
    },
  }), []);
  // onReady: the editor shows the text it was made with; one loaded meanwhile (a restore, theirs) goes in now.
  const draftNow = useRef(draft);
  draftNow.current = draft;
  const madeWith = useRef<string>(undefined);
  // The preview first draws after the editor is on screen, so opening never waits for it.
  const [previewReady, setPreviewReady] = useState(false);
  // switchEditor hands the text to the other editor as it stands, so nothing typed in the last moment is lost.
  const switchEditor = (next: typeof kind) => {
    if (handle) madeWith.current = handle.markdown();
    setHandle(undefined);
    setKind(next);
  };
  const onReady = (ready: EditorHandle) => {
    setHandle(ready);
    requestAnimationFrame(() => { setTimeout(() => setPreviewReady(true), 0); });
    if (madeWith.current !== undefined && madeWith.current !== draftNow.current.body) ready.load(draftNow.current.body);
  };
  // The preview follows the text at low priority: rendering a long article takes tens of milliseconds, and typing
  // goes first (the editor tells the page of typing 120 ms after it stops, then this renders). It starts empty
  // (null) so the first frame shows the editor without waiting for it.
  const previewText = useDeferredValue<string | null>(draft.body, null);
  // The library videos the text names, for their poster and size in the preview; a 404 is a video the
  // library does not have, which the preview leaves out and names, as the help center does.
  const ids = useMemo(() => (previewText === null ? [] : videoIds(previewText)), [previewText]);
  // combine runs again only when an answer changes (it is stable for the same ids), so the preview gets the
  // same map until then and does not render again on every keystroke.
  const combineVideos = useCallback((answers: { data?: KBMediaDetails; isError: boolean; error: unknown }[]) => {
    const known = new Map<string, PreviewVideo>();
    answers.forEach((answer, index) => {
      const videoId = ids[index]!;
      if (answer.data) known.set(videoId, answer.data.kind === 'video' && !answer.data.deleted_at
        ? { poster: answer.data.poster_url, width: answer.data.width, height: answer.data.height } : null);
      // Only a 404 says the library has no such video; a failure that may pass leaves it as not looked up.
      else if (answer.isError && answer.error instanceof Error && answer.error.message === 'API 404') known.set(videoId, null);
    });
    return known;
  }, [ids]);
  const library = useQueries({
    queries: ids.map((videoId) => ({ queryKey: ['kb-media-details', videoId], queryFn: () => mediaApi.details(videoId), retry: false, staleTime: 60_000 })),
    combine: combineVideos,
  });
  // submit saves, or first asks about new images without alt text (set below, once those are known).
  const submit = useRef(() => undefined as void);
  const onKeyDown = (event: KeyboardEvent) => {
    if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 's') {
      event.preventDefault();
      submit.current();
    }
  };
  // An image annotated in the visual editor replaces the original in the saved text, which then shows.
  const annotation = useImageAnnotation({ article: base, blocked: busy || conflict, unsaved: () => saving.current || unsaved.current(),
    reload: async () => {
      const fresh = await latest();
      if (!fresh) return;
      show(fresh);
      client.setQueryData(['kb-article', fresh.id], fresh);
      void refresh();
    },
    notice: setNotice });
  const restoreVersion = async (version: number) => {
    if (!base) return;
    // Restoring replaces the text on screen, so unsaved edits are saved or dropped first, never lost.
    if (unsaved.current()) throw new InvalidRequestError(kbMessages.restoreNeedsSave);
    const restored = await kbApi.restoreVersion(base.id, version, base.updated_at);
    setBase(restored);
    show(restored);
    client.setQueryData(['kb-article', restored.id], restored);
    void refresh();
  };

  // The list of files is saved on its own, at once: text typed meanwhile stays in the form, and the next save
  // sends the updated_at this answer gave. Two lists saved one after another read the newest article here.
  const setAttachments = async (mediaIds: string[]): Promise<KBAttachment[]> => {
    const changed = await kbApi.setAttachments(rawNow.current!.id, mediaIds, editable(rawNow.current!).updated_at);
    rawNow.current = changed;
    setBase(changed);
    client.setQueryData(['kb-article', changed.id], changed);
    void refresh();
    return editable(changed).attachments;
  };

  // Excluding from AI, including again or changing who can see it leaves the text as it is, so an edit in progress stays.
  const aiChanged = (changed: KBArticle, text: string) => {
    setBase(changed);
    client.setQueryData(['kb-article', changed.id], changed);
    setNotice(text);
    void refresh();
  };
  // The note goes with the exclusion; the keyboard focus moves to the box's button, which stays.
  const aiChangedFromNote = (changed: KBArticle, text: string) => {
    aiChanged(changed, text);
    requestAnimationFrame(() => document.getElementById(`${id}-ai-button`)?.focus());
  };

  // The open flags as the server last counted them (a clear here, or the replies read again after one elsewhere): only
  // that count changes, so what is typed and the version every save sends stay. At none the box goes; the list's mark
  // goes with it, and the focus moves on to the next box when this member pressed Clear or was in the box.
  const conflictsChanged = useCallback((open: number, cleared: boolean) => {
    const now = rawNow.current;
    if (!now || open === now.open_conflicts) return;
    const inBox = document.getElementById(`${id}-conflicts`)?.closest('section')?.contains(document.activeElement) ?? false;
    const counted = (article: KBArticle) => ({ ...article, open_conflicts: open });
    rawNow.current = counted(now);
    setBase((current) => current && counted(current));
    client.setQueryData<KBArticle>(['kb-article', now.id], (current) => current && counted(current));
    void client.invalidateQueries({ queryKey: ['kb-articles'] });
    if (open > 0) return;
    if (cleared) setNotice(conflictsMessages.clearedNotice);
    if (cleared || inBox) requestAnimationFrame(() => document.getElementById(`${id}-votes`)?.focus());
  }, [client, id]);

  const status = base?.status ?? 'draft';
  const heading = base ? kbMessages.editArticleHeading(base.title) : kbMessages.newArticleHeading;
  const phone = usePhone();
  // The help center decides whether Published is public; the bar and the details say so, with the way to turn it on.
  const center = useQuery({ queryKey: ['help-center'], queryFn: kbApi.helpCenter });
  const isPublic = center.data?.enabled;
  const collectionName = tree.find((node) => node.collection.id === draft.collection_id)?.collection.name;
  const [detailsOpen, setDetailsOpen] = useState(false);
  const [deleting, setDeleting] = useState(false);
  // askingAlt: what waits for the answer about images without alt text, publishing a draft or publishing changes.
  const [askingAlt, setAskingAlt] = useState<'publish' | 'changes'>();
  const [altFor, setAltFor] = useState<MissingAlt>();
  // Images in the text without alt text: the side column lists them, and publishing asks about them again.
  const missing = useMemo(() => missingAlt(draft.body), [draft.body]);
  const missingNames = useQueries({
    queries: missing.map((image) => ({ queryKey: ['kb-media-details', image.id ?? image.url], queryFn: () => mediaApi.details(image.id!), enabled: image.id !== undefined, retry: false, staleTime: 60_000 })),
  });
  const nameOf = (image: MissingAlt, at: number) => missingNames[at]?.data?.name || image.fallback;
  // Where a collection requires approval, Publish waits for a teammate's approval of the saved text.
  const approval = useTextApproval({ articleId: base?.id, collections, version: raw?.updated_at, dirty,
    collectionIds: [...(raw?.collection_ids ?? []), ...(raw?.draft?.collection_ids ?? []), draft.collection_id, ...draft.extras] });
  const blocked = approval.blocked;
  const reasonId = `${id}-approval`;
  const publish = () => { if (blocked) return; if (missing.length > 0) setAskingAlt('publish'); else void save('published'); };
  // Publishing changes asks too when they bring in an image without alt text the published version does not
  // have: that image would go on the help center at once. A save of a published article keeps it off.
  const liveMissing = useMemo(() => (raw ? missingAlt(raw.body_md).map((image) => image.markdown) : []), [raw]);
  const newMissing = missing.filter((image, at) => missing.slice(0, at + 1).filter((each) => each.markdown === image.markdown).length
    > liveMissing.filter((markdown) => markdown === image.markdown).length);
  submit.current = () => { void save(); };
  // Publishing the changes or discarding them sends the version they were saved with; the answer is the article
  // without them, on screen at once.
  const publishDraft = useCreateAction((of: { id: string; updatedAt: string }, key: string) => kbApi.publishDraft(of.id, of.updatedAt, key));
  const draftAction = async (act: (of: KBArticle) => Promise<KBArticle>, done: string) => {
    if (!base || busy || saving.current) return;
    setBusy(true);
    setProblem(undefined);
    try {
      const answered = await act(base);
      setBase(answered);
      show(answered);
      client.setQueryData(['kb-article', answered.id], answered);
      setConflict(false);
      setNotice(done);
      void refresh();
    } catch (error) {
      if (error instanceof ChangedElsewhereError) changedElsewhere();
      else setProblem(reason(error, kbMessages.articleActionFailed));
    } finally {
      setBusy(false);
    }
  };
  const publishChanges = () => draftAction((of) => publishDraft.run({ id: of.id, updatedAt: of.updated_at }), draftMessages.changesPublished);
  const discardChanges = () => draftAction((of) => kbApi.discardDraft(of.id, of.updated_at), draftMessages.changesDiscarded);
  const askPublishChanges = () => { if (newMissing.length > 0) setAskingAlt('changes'); else void publishChanges(); };
  const disabledSave = busy || invalid || (base !== undefined && !dirty && !autosave.pending);
  const saveLabel = busy ? kbMessages.saving : base ? kbMessages.saveChanges : kbMessages.saveDraft;
  const publishLabel = dirty || !base ? kbMessages.saveAndPublish : kbMessages.publish;
  const needsCollection = !draft.collection_id ? `${id}-needs-collection` : undefined;
  const actions: MenuItem[] = [
    ...(base ? [
      { label: kbMessages.viewOnHelpCenter, icon: 'external' as const, hint: status !== 'published' ? kbMessages.draft : isPublic === false ? kbMessages.helpCenterOffShort : undefined,
        disabled: status !== 'published' || isPublic !== true, onSelect: () => window.open(teamLink(base.url), '_blank', teamRel) },
      { label: kbMessages.copyLink, icon: 'copy' as const, onSelect: () => void navigator.clipboard.writeText(base.url).then(() => setNotice(kbMessages.linkCopied)) },
      { label: kbMessages.versionHistory, icon: 'history' as const, onSelect: () => setHistoryOpen(true) },
    ] : []),
    status === 'published'
      ? { label: kbMessages.unpublish, icon: 'globe' as const, disabled: busy || invalid, onSelect: () => void save('draft') }
      : { label: publishLabel, icon: 'globe' as const, hint: blocked ? r.approvalNeeded : undefined, disabled: busy || invalid || blocked !== undefined, onSelect: publish },
    ...(base ? [{ label: kbMessages.deleteArticleMenu, icon: 'trash' as const, danger: true, separated: true, onSelect: () => setDeleting(true) }] : []),
  ];
  const stateWords = [status === 'published' ? (isPublic === false ? kbMessages.notPublicShort : '') : '', raw?.has_draft ? draftMessages.unpublishedChanges : '', autosave.word || (savedOnce ? kbMessages.saved : '')].filter(Boolean);
  const details = (
    <>
      <section className="kb-side-box" aria-labelledby={`${id}-visibility`}>
        <h3 id={`${id}-visibility`}>{kbMessages.articleStatus}</h3>
        <div className="kb-side-status">
          <span className="kb-dot-status" data-status={status}>{status === 'published' ? kbMessages.published : kbMessages.draft}</span>
          <span>{status === 'published' ? (isPublic === false ? kbMessages.notPublicHelpCenter : kbMessages.statusPublished) : kbMessages.statusDraft}</span>
        </div>
        {isPublic === false && <a className="button-link" href="/knowledge/settings#help-center-heading">
          <Icon name="globe" />{kbMessages.turnOnHelpCenter}</a>}
      </section>
      {raw && <ArticleAuthorBox headingId={`${id}-author`} article={raw} onChanged={aiChanged} />}
      <ArticleVisibilityBox headingId={`${id}-who`} article={raw} onChanged={aiChanged} value={newVisibility} onChoose={setNewVisibility} />
      {base && !phone && <ArticleAIBox article={base} timezone={timezone} headingId={`${id}-ai`} onChanged={aiChanged} />}
      {(!base || status !== 'published' || raw?.has_draft || dirty) && <ArticleReviewBox articleId={base?.id} approval={approval} dirty={dirty} saved={base !== undefined}
        headingId={`${id}-review`} reasonId={reasonId} />}
      {raw && <ArticleSourcesBox source={raw.gap_source} reply={raw.reply_source} email={raw.email_source} headingId={`${id}-sources`} />}
      {base && <ArticleTranslationsBox article={base} headingId={`${id}-translations`} />}
      {base && <ArticleStatsBox articleId={base.id} headingId={`${id}-stats`} />}
      {base && base.open_conflicts > 0 && <ArticleConflictsBox articleId={base.id} timezone={timezone} headingId={`${id}-conflicts`} onOpenChange={conflictsChanged} />}
      {base && <ArticleVotesBox articleId={base.id} title={base.title} timezone={timezone} headingId={`${id}-votes`} />}
      {missing.length > 0 && <section className="kb-alt-warn" aria-labelledby={`${id}-alt-warn`}>
        <strong id={`${id}-alt-warn`}>{kbMessages.imagesWithoutAlt(missing.length)}</strong>
        <span>{kbMessages.imagesWithoutAltHelp}</span>
        <ul>{missing.slice(0, 3).map((image, at) => (
          <li key={`${image.url}-${at}`}><span title={nameOf(image, at)}>{nameOf(image, at)}</span>
            <button type="button" aria-label={kbMessages.addAltFor(nameOf(image, at))} onClick={() => { setDetailsOpen(false); setAltFor({ ...image, fallback: nameOf(image, at) }); }}>{kbMessages.addAlt}</button></li>
        ))}</ul>
        {missing.length > 3 && <span className="kb-hint">{kbMessages.andMoreImages(missing.length - 3)}</span>}
      </section>}
      <section className="kb-side-box" aria-labelledby={`${id}-placement`}>
        <h3 id={`${id}-placement`}>{kbMessages.placement}</h3>
        <CollectionsField id={id} tree={tree} value={{ home: draft.collection_id, extras: draft.extras }}
          onChange={(next) => set({ collection_id: next.home, extras: next.extras })} />
        {collectionsFailed && <small className="error-copy">{kbMessages.collectionsFailed}</small>}
        {!draft.collection_id && <small id={`${id}-needs-collection`} className="kb-hint">{kbMessages.needsCollection}</small>}
        {base && <div className="field"><label htmlFor={`${id}-slug-input`}>{kbMessages.articleSlug}</label>
          <input id={`${id}-slug-input`} value={draft.slug} aria-describedby={`${id}-slug ${id}-slug-tip`} onChange={(event) => set({ slug: event.target.value })} />
          <small className="kb-hint"><span id={`${id}-slug`}>{kbMessages.articleSlugHelp(base.number, draft.slug.trim())}</span>{' '}
            <HelpTip label={kbMessages.articleSlug} text={kbMessages.articleSlugTip} id={`${id}-slug-tip`} /></small></div>}
      </section>
      <ArticleTagsField headingId={`${id}-tags`} value={draft.tags} onChange={(tags) => set({ tags })} />
      <section className="kb-side-box" aria-labelledby={`${id}-search`}>
        <h3 id={`${id}-search`}>{seoMessages.searchEngines}</h3>
        <p className="kb-hint"><span id={`${id}-search-help`}>{seoMessages.seoHelp}</span>{' '}
          <HelpTip label={seoMessages.searchEngines} text={seoMessages.seoTip} id={`${id}-search-tip`} /></p>
        <div className="field"><label htmlFor={`${id}-seo-title`}>{seoMessages.seoTitle}</label>
          <input id={`${id}-seo-title`} value={draft.seo_title} placeholder={draft.title.trim()} aria-describedby={`${id}-search-help ${id}-search-tip ${id}-seo-title-count`}
            aria-invalid={seoTitleLength > maxSEOTitle || undefined} onChange={(event) => set({ seo_title: event.target.value })} />
          <small id={`${id}-seo-title-count`} className={seoTitleLength > maxSEOTitle ? 'error-copy' : 'kb-hint'}>{kbMessages.characters(seoTitleLength, maxSEOTitle)}</small></div>
        <div className="field"><label htmlFor={`${id}-seo-description`}>{seoMessages.seoDescription}</label>
          <textarea id={`${id}-seo-description`} rows={3} value={draft.seo_description} aria-describedby={`${id}-search-help ${id}-search-tip ${id}-seo-description-count`}
            aria-invalid={seoDescriptionLength > maxSEODescription || undefined} onChange={(event) => set({ seo_description: event.target.value })} />
          <small id={`${id}-seo-description-count`} className={seoDescriptionLength > maxSEODescription ? 'error-copy' : 'kb-hint'}>{kbMessages.characters(seoDescriptionLength, maxSEODescription)}</small></div>
      </section>
      <section className="kb-side-box" aria-labelledby={`${id}-contents`}>
        <h3 id={`${id}-contents`}>{contentsMessages.heading}</h3>
        <label className="check-row"><input type="checkbox" checked={draft.show_contents} aria-describedby={`${id}-contents-help`}
          onChange={(event) => set({ show_contents: event.target.checked })} /><span>{contentsMessages.show}</span></label>
        <small id={`${id}-contents-help`} className="kb-hint">{contentsMessages.help}</small>
      </section>
    </>
  );
  const more = <KBMenu label={kbMessages.moreArticleActions} title={draft.title.trim() || heading} items={actions} buttonClassName="kb-more-button" trigger={<Icon name="more" />} />;
  return (
    <main className="kb-frame kb-editor-page" aria-label={heading}>
      <p className="sr-only" role="status" aria-live="polite">{notice}</p>
      <header className="kb-art-bar">
        <nav className="kb-crumbs" aria-label={kbMessages.breadcrumb}>
          <BackLink />
          {collectionName && <><span aria-hidden="true">/</span><a href={`/knowledge?${new URLSearchParams({ collection: draft.collection_id })}`}>{collectionName}</a></>}
          <span aria-hidden="true">/</span><span aria-current="page">{draft.title.trim() || heading}</span>
        </nav>
        {!phone && <>
          <span className="kb-art-state">
            <span className="kb-dot-status" data-status={status}>{status === 'published' ? kbMessages.published : kbMessages.draft}</span>
            {stateWords.map((word) => <span key={word}>· {word}</span>)}
          </span>
          <span className="kb-art-acts">
            {status !== 'published' && <button type="button" disabled={busy || invalid || blocked !== undefined} aria-describedby={blocked ? reasonId : needsCollection} title={blocked}
              onClick={publish}>{publishLabel}</button>}
            <button className="primary-action" type="submit" form={`${id}-form`} disabled={disabledSave} aria-describedby={needsCollection}>{saveLabel}</button>
            {more}
          </span>
        </>}
      </header>
      {(startNotice || autosave.restoreBar || raw?.draft || conflict || problem || tooLong || uploading > 0 || imageProblems.length > 0 || base?.has_source_html || (base?.ai_exclusion && !phone)) && <div className="kb-editor-notes">
        {startNotice && !base && <p role="status" className="warning-note">{startNotice}</p>}
        {base?.ai_exclusion && !phone && <ArticleAINote article={base} onChanged={aiChangedFromNote} />}
        {raw?.draft && <ArticleDraftBar article={raw} title={draft.title} body={bodyNow} busy={busy} dirty={dirty} blocked={blocked} onPublish={askPublishChanges} onDiscard={discardChanges} />}
        {autosave.restoreBar}
        {conflict && <ConflictCompare message={kbMessages.changedElsewhere} theirs={theirs} mine={{ title: draft.title, body: draft.body }} busy={busy}
          onKeepMine={() => void keepMine()} onLoadTheirs={() => void loadTheirs()} />}
        {problem && <p role="alert" className="error-copy">{problem}</p>}
        {tooLong && <p role="alert" className="error-copy">{kbMessages.tooLong(bodyLength - maxBody)}</p>}
        {uploading > 0 && <p role="status" className="kb-hint">{kbMessages.waitingForImages}</p>}
        {imageProblems.map((text) => <p key={text} role="alert" className="error-copy">{text}</p>)}
        {base?.has_source_html && <p className="muted-copy">{kbMessages.importedNotice} <HelpTip label={kbMessages.importedLabel} text={kbMessages.importedTip} /></p>}
      </div>}
      <form id={`${id}-form`} className="kb-editor" aria-label={heading} onKeyDown={onKeyDown} onSubmit={(event) => { event.preventDefault(); submit.current(); }}>
        <div className="kb-editor-main">
          <div className="field kb-title-field"><label htmlFor={`${id}-title`} className="sr-only">{kbMessages.articleTitle}</label>
            <input id={`${id}-title`} value={draft.title} required placeholder={kbMessages.articleTitle} aria-invalid={titleLength > maxTitle || undefined} aria-describedby={titleLength > maxTitle ? `${id}-title-error` : undefined}
              onChange={(event) => set({ title: event.target.value })} />
            {titleLength > maxTitle && <small id={`${id}-title-error`} className="error-copy">{kbMessages.titleTooLong(titleLength - maxTitle)}</small>}</div>
          <div className="kb-editor-card">
            <div className="kb-editor-head">
              <div className="kb-tabs" role="tablist" aria-label={kbMessages.editorTabs}>
                {modes.map((name, at) => (
                  <button key={name} type="button" role="tab" id={`${id}-${name}-tab`} aria-controls={`${id}-panel`} aria-selected={mode === name}
                    tabIndex={mode === name ? 0 : -1} onClick={() => setMode(name)}
                    onKeyDown={(event) => {
                      if (event.key !== 'ArrowLeft' && event.key !== 'ArrowRight') return;
                      const next = modes[(at + (event.key === 'ArrowRight' ? 1 : modes.length - 1)) % modes.length];
                      setMode(next);
                      document.getElementById(`${id}-${next}-tab`)?.focus();
                    }}>
                    {name === 'edit' ? kbMessages.write : name === 'split' ? kbMessages.split : kbMessages.preview}</button>
                ))}
              </div>
              {mode !== 'preview' && <InsertTemplateMenu disabled={!handle} defaultTemplateId={collections.find((item) => item.id === draft.collection_id)?.default_template_id}
                onInsert={(body) => handle?.insert(body)} />}
              <small id={`${id}-count`} className={tooLong ? 'error-copy kb-count' : 'kb-count'}>{kbMessages.characters(bodyLength, maxBody)}</small>
              <small id={`${id}-help`} className="sr-only">{kind === 'visual' ? kbMessages.bodyHelpVisual : kbMessages.bodyHelp}</small>
              <EditorKindSwitch kind={kind} disabled={!handle || uploading > 0 || handle.uploading()} onChoose={switchEditor} />
            </div>
            <div role="tabpanel" id={`${id}-panel`} className="kb-editor-panel" aria-labelledby={`${id}-${mode}-tab`}>
              <Part key={kind} part={kind === 'visual' ? visualPart : editorPart} failed={<div className="kb-editor-loading"><PartUnavailable /></div>} render={({ default: Editor }) => {
                madeWith.current ??= draft.body;
                return <Editor initial={madeWith.current} uploads={imageHooks} label={kind === 'visual' ? kbMessages.bodyVisual : kbMessages.body} describedBy={`${id}-help ${id}-count`} invalid={tooLong} mode={mode}
                  preview={mode === 'edit' || !previewReady || previewText === null ? undefined : <MarkdownPreview text={previewText} library={library} />} articleId={article?.id} annotate={annotation} onChange={(text) => set({ body: text })} onReady={onReady} />;
              }} />
              {!handle && <p role="status" className="kb-editor-loading kb-hint">{kbMessages.loadingEditor}</p>}
            </div>
          </div>
          <ArticleAttachments files={base?.attachments ?? []} onSet={base ? setAttachments : undefined} incoming={attachIn} />
        </div>
        {!phone && <aside className="kb-editor-side" aria-label={kbMessages.articleSettings}>{details}</aside>}
      </form>
      {/* On a phone the page opens on the title and the text; the AI box follows them, and visibility and placement open from Details. */}
      {base && phone && <ArticleAIBox article={base} timezone={timezone} headingId={`${id}-ai`} onChanged={aiChanged} />}
      {phone && <div className="kb-phone-bar" role="region" aria-label={kbMessages.articleActions}>
        <span className="kb-phone-state">
          <span className="kb-dot-status" data-status={status}>{status === 'published' ? kbMessages.published : kbMessages.draft}</span>
          <span>{stateWords.join(' · ')}</span>
        </span>
        <button type="button" className="kb-details-button" aria-haspopup="dialog" aria-label={kbMessages.detailsLabel(missing.length)} onClick={() => setDetailsOpen(true)}>
          {kbMessages.details}{missing.length > 0 && <span className="kb-badge-count" aria-hidden="true">{missing.length}</span>}</button>
        {more}
        {/* A saved draft has nothing to save: its next step, Publish, takes the place of Save. */}
        {status !== 'published' && base && !dirty && !autosave.pending
          ? <button type="button" className="primary-action" disabled={busy || invalid || blocked !== undefined} title={blocked} onClick={publish}>{kbMessages.publish}</button>
          : <button className="primary-action" type="submit" form={`${id}-form`} disabled={disabledSave} aria-describedby={needsCollection}>{saveLabel}</button>}
      </div>}
      {phone && detailsOpen && <KBDialog title={kbMessages.details} className="kb-details-sheet" fieldFirst={false} closeLabel={kbMessages.closeDetails} onClose={() => setDetailsOpen(false)}>{details}</KBDialog>}
      {deleting && base && <KBDialog title={kbMessages.deleteHeading(base.title)} role="alertdialog" onClose={() => setDeleting(false)} footer={<>
        <button type="button" className="ghost" disabled={busy} onClick={() => setDeleting(false)}>{kbMessages.cancel}</button>
        <button type="button" className="danger-solid" disabled={busy} onClick={() => void remove()}>{kbMessages.confirmDelete}</button>
      </>}><p className="muted-copy">{kbMessages.deleteBody} <HelpTip label={kbMessages.trashLabel} text={kbMessages.deleteTip} /></p></KBDialog>}
      {askingAlt && <KBDialog title={kbMessages.imagesWithoutAlt(missing.length)} role="alertdialog" onClose={() => setAskingAlt(undefined)} footer={<>
        <button type="button" className="ghost" onClick={() => setAskingAlt(undefined)}>{kbMessages.cancel}</button>
        <button type="button" className="primary-action" disabled={busy || invalid} onClick={() => { const then = askingAlt; setAskingAlt(undefined); void (then === 'publish' ? save('published') : publishChanges()); }}>
          {kbMessages.publishAnyway}</button>
      </>}>
        <p className="muted-copy">{askingAlt === 'publish' ? kbMessages.publishAltHelp : kbMessages.changesAltHelp}{' '}
          <HelpTip label={kbMessages.altLabel} text={askingAlt === 'publish' ? kbMessages.publishAltTip : kbMessages.changesAltTip} /></p>
        <ul className="kb-alt-list">{missing.map((image, at) => (
          <li key={`${image.url}-${at}`}><span title={nameOf(image, at)}>{nameOf(image, at)}</span>
            <button type="button" aria-label={kbMessages.addAltFor(nameOf(image, at))} onClick={() => { setAskingAlt(undefined); setAltFor({ ...image, fallback: nameOf(image, at) }); }}>{kbMessages.addAlt}</button></li>
        ))}</ul>
      </KBDialog>}
      {altFor && <AltDialog image={altFor} library={missingNames[missing.findIndex((each) => each.markdown === altFor.markdown)]?.data}
        onSave={(alt) => { handle?.replace(altFor.markdown, altFor.markdown.replace(/^!\[\s*\]/, `![${alt.replace(/[[\]\\\n]/g, ' ')}]`)); setAltFor(undefined); }}
        onClose={() => setAltFor(undefined)} />}
      {/* key: a save, a restore or an AI exclusion adds a version, so an open history loads again. */}
      {base && historyOpen && <KBDialog title={kbMessages.versionHistory} className="kb-history" phone="full" closeLabel={kbMessages.closeHistory}
        onClose={() => setHistoryOpen(false)}>
        <SavedReplyHistory<KBArticleVersion> key={`${base.updated_at}-${base.last_change?.version}`} title={base.title} timezone={timezone} load={(before) => kbApi.versions(base.id, before)}
          text={(version) => version.body_md} changes={versionChanges} failedMessage={kbMessages.articleActionFailed}
          onRestore={restoreVersion} onClose={() => setHistoryOpen(false)} />
      </KBDialog>}
    </main>
  );
}

interface MissingAlt {
  // markdown is the image as the text holds it, `![](url)`; id the library item when the address is one.
  markdown: string;
  url: string;
  id?: string;
  fallback: string;
}

// missingAlt lists the images of a text that have no alt text, in order.
export function missingAlt(text: string): MissingAlt[] {
  const found: MissingAlt[] = [];
  for (const match of text.matchAll(/!\[\s*\]\(\s*<?([^)\s>]+)>?(?:\s+"[^"]*")?\s*\)/g)) {
    const url = match[1]!;
    const id = /\/api\/v1\/kb\/images\/([0-9a-f-]{36})/.exec(url)?.[1];
    found.push({ markdown: match[0], url, id, fallback: kbMessages.imageNumber(found.length + 1) });
  }
  return found;
}

// AltDialog asks for an image's alt text; it goes in the text, and in the library when the library has none.
function AltDialog({ image, library, onSave, onClose }: { image: MissingAlt; library?: KBMediaDetails; onSave: (alt: string) => void; onClose: () => void }) {
  const [alt, setAlt] = useState('');
  const [busy, setBusy] = useState(false);
  const save = async () => {
    const text = alt.trim();
    if (!text || busy) return;
    setBusy(true);
    // The library keeps the alt text for the next article; kept is sent as it is (a new alt text would keep it).
    if (library && !library.alt.trim()) await updateFields(library, { alt: text, kept: library.kept }).catch(() => undefined);
    onSave(text);
  };
  return (
    <KBDialog title={kbMessages.altFor(image.fallback)} onClose={onClose} footer={<>
      <button type="button" className="ghost" onClick={onClose}>{kbMessages.cancel}</button>
      <button type="button" className="primary-action" disabled={!alt.trim() || busy} onClick={() => void save()}>{kbMessages.addAlt}</button>
    </>}>
      <img className="kb-alt-preview" src={image.url} alt="" />
      <label className="field">{kbMessages.altLabel}
        <input value={alt} maxLength={500} placeholder={kbMessages.pickerAltPlaceholder} onChange={(event) => setAlt(event.target.value)}
          onKeyDown={(event) => { if (event.key === 'Enter') { event.preventDefault(); void save(); } }} /></label>
      <p className="kb-hint">{kbMessages.pickerSavedToLibrary}</p>
    </KBDialog>
  );
}

// versionChanges names what a version changed from the one before it.
function versionChanges(version: KBArticleVersion, previous: KBArticleVersion): string[] {
  if (version.author_change) return [kbMessages.authorChangedFromTo(kbMessages.authorName(version.author_change.from), kbMessages.authorName(version.author_change.to))];
  return [
    ...(version.title !== previous.title ? [savedReplyMessages.savedReplyTitleChanged] : []),
    ...(version.slug !== previous.slug ? [kbMessages.slugChanged] : []),
    ...(version.body_md !== previous.body_md ? [savedReplyMessages.savedReplyTextChanged] : []),
    ...(version.status !== previous.status ? [version.status === 'published' ? kbMessages.published : kbMessages.draft] : []),
    ...(version.collection_id !== previous.collection_id ? [kbMessages.movedCollection] : []),
  ];
}

// cancelVideoUpload throws an unfinished video upload away on the server; keepalive outlives a closing page.
function cancelVideoUpload(session: { id?: string }) {
  if (!session.id) return;
  void sessionFetch(`/api/v1/kb/media-uploads/${session.id}`, { method: 'DELETE', keepalive: true }).catch(() => undefined);
  session.id = undefined;
}

// altText describes an image by its file name, without the characters that would end the Markdown.
function altText(name: string): string {
  const text = name.replace(/\.[^.]+$/, '').replace(/[[\]\\\n]/g, ' ').trim();
  return text || kbMessages.imageAlt;
}
