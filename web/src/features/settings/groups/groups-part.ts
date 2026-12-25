import { lazyPart } from '../../../ui/lazy-part';
// Its styles load with Settings, not with the tab: a CSS file of the part's own would be listed in the first bundle.
import './groups-settings.css';

// The Groups tab of Settings → Members (#442) loads in its own chunk.
export const groupsPart = lazyPart(() => import('./groups-tab'));
