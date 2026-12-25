# Design System: Seonology Journey (seonology-journey)

## Visual Direction
- Token-first UI system defined in `apps/web/src/theme/tokens.css` and `apps/web/src/app/theme.ts`, stripping default Tailwind color scales via `@theme { --color-*: initial; }`. Never introduce ungrounded arbitrary Tailwind palette colors outside `tokens.css`.
- **Light mode (default)**: White canvas (`#ffffff`), raised surfaces (`#f5f5f5`, `#e7e7e7`, `#d9d9d9`), primary text (`#111111`), secondary text (`#383838`), caption (`#a1a1a2`), hairlines (`#e1e1e1`), primary blue accent (`#0e4799`, tint `#e7f8ff`, text `#ffffff`), semantic states ok (`#085e22` / `#e4f6da`), warn (`#c45000` / `#ffe9d5`), danger (`#a7061d`).
- **Dark mode (`:root[data-theme='dark']`)**: Deep dark canvas (`#07080a`), surfaces (`#101111`, `#18191a`, `#313133`), primary text (`#f4f4f6`), secondary text (`#c2c7ca`), caption (`#78787c`), border (`#242728`), primary blue (`#57c1ff` with dark on-primary text `#18191a` for contrast, tint `#13242f`), semantic states ok (`#59d499`), warn (`#ffc533`), danger (`#ff6161`).
- **Trip category dot colors**: `schedule`, `transit`, `lodging`, `dining`, `visit`, `etc` tokens must remain semantically distinct in both light and dark modes.

## Typography & Layout
- Bundled local font `@fontsource-variable/inter` (`--font-sans: 'Inter Variable', system-ui, sans-serif`) and system monospace (`--font-mono`). Do not switch to external Google Fonts CDN requests.
- Responsive base scale: mobile `15px` (`1.55rem` line-height, `-0.015rem` tracking), desktop `>= 1024px` `16px` (`1.5` line-height).
- Container and geometry tokens: `--container-page: 1124px`, `--spacing: 4px`, `--page-pad: 16px` (`32px` desktop), `--bar-h: 56px`, radii `--radius-md: 8px`, `--radius-card: 12px`, `--radius-sheet: 16px`, `--radius-modal: 24px`, `--radius-pill: 50px`.
- Respect mobile safe-area insets (`--safe-top`, `--safe-bottom`) and prevent horizontal overflow (`overflow-x: hidden`).

## Interactive & Accessibility Constraints
- Preserve `:focus-visible` (`2px solid var(--color-primary)`, `outline-offset: 2px`) across buttons, navigation, sheets, modals, drag-and-drop itinerary controls (`@dnd-kit/core`), and map views (`@vis.gl/react-google-maps`).
- Maintain WCAG AA contrast in both light and dark themes (never use white text on `#57c1ff` in dark mode; keep `--color-on-primary: #18191a`).
- Use bundled Ionicons inline SVG (`ionicons`) cleanly with accessible labels; never add emojis or redundant UI component libraries.
- Preserve `i18next` multilingual keys and smooth mobile/desktop map and photo-lightbox (`--color-scrim`) interactions.
