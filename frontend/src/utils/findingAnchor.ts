// findingAnchor.ts — the DOM anchor that links a First Step to its finding.
export function findingAnchorId(findingId: string): string {
  return `finding-${findingId}`;
}

/** Open the collapsible section that holds the target finding, if any. */
export function revealFindingAnchor(findingId: string): void {
  const target = document.getElementById(findingAnchorId(findingId));
  const details = target?.closest('details') as HTMLDetailsElement | null;
  if (details) {
    details.open = true;
  }
}
