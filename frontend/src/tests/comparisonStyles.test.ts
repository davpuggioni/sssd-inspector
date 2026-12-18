// comparisonStyles.test.ts — the comparison view must keep its contrast
// overrides: the finding ID must stay readable over report code styles, and
// open details must not fall back to the light title background in dark mode.
import { describe, expect, it } from 'vitest';
import reportCss from '../styles/report.css?raw';

const css = reportCss.replace(/\/\*[\s\S]*?\*\//g, '').replace(/\s+/g, ' ');

function ruleBody(selector: string): string {
  const marker = `${selector} {`;
  const start = css.indexOf(marker);
  expect(start, `missing CSS rule: ${selector}`).toBeGreaterThanOrEqual(0);
  const end = css.indexOf('}', start);
  expect(end, `unclosed CSS rule: ${selector}`).toBeGreaterThan(start);
  return css.slice(start + marker.length, end);
}

describe('comparison view contrast styles', () => {
  it('keeps the comparison ID readable in light and dark themes', () => {
    const light = ruleBody('.report-wrapper .comparison-id');
    expect(light).toContain('color: #3c4043');
    expect(light).toContain('background: rgba(128, 128, 128, 0.14)');
    expect(light).toContain('opacity: 1');

    const dark = ruleBody('.dark-mode .report-wrapper .comparison-id');
    expect(dark).toContain('color: #e0e0e0');
    expect(dark).toContain('background: rgba(255, 255, 255, 0.12)');
  });

  it('makes the Supportconfig A/B labels inherit the theme text color', () => {
    const base = ruleBody('.report-wrapper .comparison-path-label');
    expect(base).toContain('color: inherit');
  });

  it('keeps open titles dark and hoverable in dark mode', () => {
    const open = ruleBody('.dark-mode .report-wrapper details[open] > summary');
    expect(open).toContain('background-color: #1a1a20');
    expect(open).toContain('border-bottom-color: #0f3460');

    const hover = ruleBody('.dark-mode .report-wrapper details[open] > summary:hover');
    expect(hover).toContain('background-color: #22222a');
  });

  it('keeps First Steps link IDs using the link text color in every state', () => {
    const visited = ruleBody('.report-wrapper a.first-step-link:visited, .report-wrapper a.first-step-link:hover');
    expect(visited).toContain('color: inherit');
    const code = ruleBody('.report-wrapper a.first-step-link code');
    expect(code).toContain('color: inherit');
  });
});
