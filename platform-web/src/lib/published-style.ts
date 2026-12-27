/**
 * The whole look of a published page (ADR-0446 decision 3): it is in the
 * document itself, and the page's policy names it by its hash.
 */
export const PUBLISHED_STYLE =
  `:root{color-scheme:light dark}` +
  `body{font-family:system-ui,-apple-system,"Pretendard","Noto Sans KR",sans-serif;` +
  `line-height:1.625;max-width:48rem;margin:0 auto;padding:3rem 1.5rem;overflow-wrap:break-word}` +
  `header p{margin:0;font-size:.875rem;opacity:.7}h1{font-size:1.875rem;margin:.25rem 0 1.5rem}` +
  `h2{font-size:1.25rem}h3{font-size:1.125rem}a{color:inherit}img{max-width:100%}` +
  `pre,code{font-family:ui-monospace,monospace}` +
  `pre{overflow-x:auto;padding:1rem;border-radius:.375rem;background:rgb(127 127 127 / .12)}` +
  `table{border-collapse:collapse}td,th{border:1px solid rgb(127 127 127 / .4);padding:.25rem .5rem}` +
  `blockquote{margin:0;padding-left:1rem;border-left:2px solid rgb(127 127 127 / .4);opacity:.8}`;
