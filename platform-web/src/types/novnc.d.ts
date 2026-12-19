// The part of noVNC's RFB client the screen view uses; the package
// ships no types.
declare module "@novnc/novnc" {
  export default class RFB extends EventTarget {
    constructor(
      target: HTMLElement,
      url: string,
      options?: { shared?: boolean },
    );
    viewOnly: boolean;
    scaleViewport: boolean;
    focusOnClick: boolean;
    focus(): void;
    disconnect(): void;
  }
}
