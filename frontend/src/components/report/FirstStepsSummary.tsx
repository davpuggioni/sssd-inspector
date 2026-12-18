// FirstStepsSummary — unified top-of-report plan: the first next step of the
// highest-priority findings, ordered by priority, with finding ID and risk.
import type { PriorityStep } from '../../api/backend';

export interface FirstStepsSummaryProps {
  steps: PriorityStep[];
}

export function FirstStepsSummary({ steps }: FirstStepsSummaryProps) {
  if (steps.length === 0) {
    return null;
  }
  return (
    <div className="first-steps">
      <h2 className="first-steps-title">First Steps (by priority)</h2>
      <ol className="first-steps-list">
        {steps.map((step, index) => (
          <li className="first-step" key={`${step.finding_id}-${index}`}>
            <div className="first-step-head">
              <code className="first-step-id">{step.finding_id}</code>{' '}
              <span className="first-step-message">{step.message}</span>{' '}
              <span className="first-step-priority">Priority: {step.priority}</span>
            </div>
            <div className="first-step-action">
              {step.title}: <code>{step.command}</code>{' '}
              <span className="first-step-risk">({step.risk})</span>
            </div>
            {step.expected ? <div className="ad-meta">Expected: {step.expected}</div> : null}
          </li>
        ))}
      </ol>
    </div>
  );
}

export default FirstStepsSummary;
