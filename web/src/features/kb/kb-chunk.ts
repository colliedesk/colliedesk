// The knowledge base pages: the list of articles and collections, and the article editor.
// One chunk with its own styles, loaded when one of them opens (kb-part.tsx).
import './kb.css';
import './kb-settings.css';
import './kb-templates.css';

export { KnowledgeRoute } from './knowledge-page';
export { ArticleRoute } from './article-editor';
export { LanguagesRoute } from './languages-page';
export { TemplatesRoute } from './templates-page';
export { ReviewsRoute } from './reviews-page';
export { ReviewRoute } from './review-page';
export { SearchesRoute } from './searches-page';
export { GapsRoute } from './gaps-page';
export { TranslationRoute } from './translation-editor';
export { MediaRoute } from './media-page';
// The library picker, for the help center's logo and icon in Settings.
export { MediaPicker } from './media-picker';
// Knowledge base → Settings: the help center's own settings.
export { HelpCenterSettingsRoute } from './help-center-settings-page';
export { HelpCenterSettingsByIdRoute } from './help-center-settings-by-id-page';
// What the Reviews tab asks, asked by the route loaders of the pages with the tabs (app.tsx).
export { prefetchReviewsTab } from './reviews-tab';
