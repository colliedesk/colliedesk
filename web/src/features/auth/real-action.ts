// What says a person is on the page. A link scanner may load it and run its scripts, but the browser marks the events a
// script makes as untrusted. 'wheel' and 'touchstart' stand for scrolling: 'scroll' also follows a script's own scrolling.
export const realActions = ['pointerdown', 'pointermove', 'keydown', 'wheel', 'touchstart'] as const;

export const isRealAction = (event: Event) => event.isTrusted && document.visibilityState === 'visible';
