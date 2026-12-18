// useRuleEditor — the load → edit → validate → save loop of a rules document.
//
// The verdict always comes from the Go service (validateRuleYAML is the
// loader's own parser), so "valid" in the Studio means exactly "the analysis
// would load this document" — SaveRuleYAML refuses anything else anyway.
import { useCallback, useEffect, useRef, useState } from 'react';
import * as backend from '../api/backend';
import type { DefinitionSaveResult, DefinitionScope, RuleValidationResult } from '../api/backend';
import { SCOPE_USER } from '../api/backend';
import { STARTER_RULES } from '../components/definitions/rulesTemplate';
import { NEXT_STEPS_FILENAME, STARTER_NEXT_STEPS } from '../components/definitions/nextStepsTemplate';
import type { StatusApi } from './useStatus';

export type DefinitionDocumentKind = 'rules' | 'nextSteps';

const DOCUMENTS: Record<DefinitionDocumentKind, { fileName: string; template: string }> = {
  rules: { fileName: 'rules.yaml', template: STARTER_RULES },
  nextSteps: { fileName: NEXT_STEPS_FILENAME, template: STARTER_NEXT_STEPS },
};

export function definitionDocumentFileName(kind: DefinitionDocumentKind): string {
  return DOCUMENTS[kind].fileName;
}

export function validationCountLabel(kind: DefinitionDocumentKind, verdict: RuleValidationResult): string {
  return kind === 'nextSteps'
    ? `${verdict.entry_count ?? 0} next-step entry(ies)`
    : `${verdict.rule_count} rule(s)`;
}

export interface RuleEditorApi {
  docKind: DefinitionDocumentKind;
  setDocKind: (kind: DefinitionDocumentKind) => void;
  content: string;
  setContent: (value: string) => void;
  scope: DefinitionScope;
  setScope: (scope: DefinitionScope) => void;
  docPath: string;
  docExists: boolean;
  docLoading: boolean;
  dirty: boolean;
  loadDocument: () => void;
  insertTemplate: () => void;
  validation: RuleValidationResult | null;
  validating: boolean;
  validate: () => void;
  saveResult: DefinitionSaveResult | null;
  saving: boolean;
  save: () => void;
}

export interface RuleEditorOptions {
  /** Called after a successful save so the inventory can be refreshed. */
  onSaved: () => void;
}

function errorText(error: unknown): string {
  return error instanceof Error ? error.message : String(error);
}

export function useRuleEditor(status: StatusApi, options: RuleEditorOptions): RuleEditorApi {
  const { show } = status;
  const [docKind, setDocKindState] = useState<DefinitionDocumentKind>('rules');
  const [content, setContent] = useState('');
  const [scope, setScopeState] = useState<DefinitionScope>(SCOPE_USER);
  const [docPath, setDocPath] = useState('');
  const [docExists, setDocExists] = useState(false);
  const [docLoading, setDocLoading] = useState(false);
  const [validation, setValidation] = useState<RuleValidationResult | null>(null);
  const [validating, setValidating] = useState(false);
  const [saveResult, setSaveResult] = useState<DefinitionSaveResult | null>(null);
  const [saving, setSaving] = useState(false);

  // Content as last read from (or written to) disk, for the dirty flag.
  const loadedRef = useRef('');
  // Monotonic request id: a response from an older document or scope is ignored.
  const loadSeq = useRef(0);

  const beginTargetSwitch = useCallback(() => {
    loadSeq.current += 1;
    setDocLoading(true);
    // Do not show or save the previous document while the new one loads.
    loadedRef.current = '';
    setContent('');
    setDocPath('');
    setDocExists(false);
    setValidation(null);
    setSaveResult(null);
  }, []);

  const confirmDiscard = useCallback(() => (
    content === loadedRef.current
      || window.confirm('Discard unsaved changes to the current document?')
  ), [content]);

  const setDocKind = useCallback((kind: DefinitionDocumentKind) => {
    if (kind === docKind || !confirmDiscard()) {
      return;
    }
    beginTargetSwitch();
    setDocKindState(kind);
  }, [beginTargetSwitch, confirmDiscard, docKind]);

  const setScope = useCallback((next: DefinitionScope) => {
    if (next === scope || !confirmDiscard()) {
      return;
    }
    beginTargetSwitch();
    setScopeState(next);
  }, [beginTargetSwitch, confirmDiscard, scope]);

  const loadDocument = useCallback(() => {
    const { fileName } = DOCUMENTS[docKind];
    const requestId = ++loadSeq.current;
    void (async () => {
      setDocLoading(true);
      setValidation(null);
      setSaveResult(null);
      try {
        const doc = docKind === 'nextSteps'
          ? await backend.readNextStepsYaml(scope)
          : await backend.readRuleYaml(scope);
        if (requestId !== loadSeq.current) {
          return;
        }
        setDocPath(doc.path);
        setDocExists(doc.exists);
        const next = doc.exists ? doc.content : '';
        loadedRef.current = next;
        setContent(next);
        if (!doc.exists) {
          show(`No ${fileName} in the ${scope} scope yet — starting from an empty document.`, 'info');
        }
      } catch (err) {
        if (requestId !== loadSeq.current) {
          return;
        }
        show(`Cannot read the ${scope} ${fileName}: ${errorText(err)}`, 'error');
      } finally {
        if (requestId === loadSeq.current) {
          setDocLoading(false);
        }
      }
    })();
  }, [docKind, scope, show]);

  // Reload when the scope changes: the editor must never show one scope's
  // document while a Save would write it into the other.
  useEffect(loadDocument, [loadDocument]);

  const insertTemplate = useCallback(() => {
    const template = DOCUMENTS[docKind].template;
    setContent((current) => (current.trim() === '' ? template : `${current}\n${template}`));
    setValidation(null);
  }, [docKind]);

  const validate = useCallback(() => {
    void (async () => {
      setValidating(true);
      try {
        const verdict = docKind === 'nextSteps'
          ? await backend.validateNextStepsYaml(content)
          : await backend.validateRuleYaml(content);
        setValidation(verdict);
        show(
          verdict.valid
            ? `Document is valid: ${validationCountLabel(docKind, verdict)} would load.`
            : `Document is not valid: ${verdict.diagnostics?.length ?? 0} problem(s) — see the verdict.`,
          verdict.valid ? 'success' : 'warning',
        );
      } catch (err) {
        show(`Validation failed: ${errorText(err)}`, 'error');
      } finally {
        setValidating(false);
      }
    })();
  }, [content, docKind, show]);

  const save = useCallback(() => {
    void (async () => {
      setSaving(true);
      try {
        const result = docKind === 'nextSteps'
          ? await backend.saveNextStepsYaml(content, scope)
          : await backend.saveRuleYaml(content, scope);
        setSaveResult(result);
        if (result.saved) {
          loadedRef.current = content;
          setDocExists(true);
          show(`Saved ${result.path} (${result.bytes} bytes)`, 'success');
          options.onSaved();
        } else {
          setValidation(result.validation);
          show('Save refused: the document is not valid — see the diagnostics.', 'warning');
        }
      } catch (err) {
        show(`Cannot save: ${errorText(err)}`, 'error');
      } finally {
        setSaving(false);
      }
    })();
  }, [content, docKind, options, scope, show]);

  return {
    docKind,
    setDocKind,
    content,
    setContent,
    scope,
    setScope,
    docPath,
    docExists,
    docLoading,
    dirty: content !== loadedRef.current,
    loadDocument,
    insertTemplate,
    validation,
    validating,
    validate,
    saveResult,
    saving,
    save,
  };
}
