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
  docReadFailed: boolean;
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

interface EditorDraft {
  content: string;
  loaded: string;
}

function draftKey(scope: DefinitionScope, kind: DefinitionDocumentKind): string {
  return `${scope}:${kind}`;
}

export function useRuleEditor(status: StatusApi, options: RuleEditorOptions): RuleEditorApi {
  const { show } = status;
  const [docKind, setDocKindState] = useState<DefinitionDocumentKind>('rules');
  const [content, setContent] = useState('');
  const [scope, setScopeState] = useState<DefinitionScope>(SCOPE_USER);
  const [docPath, setDocPath] = useState('');
  const [docExists, setDocExists] = useState(false);
  const [docLoading, setDocLoading] = useState(false);
  const [docReadFailed, setDocReadFailed] = useState(false);
  const [validation, setValidation] = useState<RuleValidationResult | null>(null);
  const [validating, setValidating] = useState(false);
  const [saveResult, setSaveResult] = useState<DefinitionSaveResult | null>(null);
  const [saving, setSaving] = useState(false);

  // Content as last read from (or written to) disk, for the dirty flag.
  const loadedRef = useRef('');
  // Monotonic request id: a response from an older document or scope is ignored.
  const loadSeq = useRef(0);
  // Unsaved text per scope and document, so switching away and back keeps it.
  const draftsRef = useRef<Record<string, EditorDraft>>({});

  const switchTarget = useCallback((kind: DefinitionDocumentKind, nextScope: DefinitionScope) => {
    const currentKey = draftKey(scope, docKind);
    if (content !== loadedRef.current) {
      draftsRef.current[currentKey] = { content, loaded: loadedRef.current };
    } else {
      delete draftsRef.current[currentKey];
    }

    loadSeq.current += 1;
    setDocLoading(true);
    setDocPath('');
    setDocExists(false);
    setValidation(null);
    setSaveResult(null);
    setDocKindState(kind);
    setScopeState(nextScope);

    const draft = draftsRef.current[draftKey(nextScope, kind)];
    loadedRef.current = draft?.loaded ?? '';
    setContent(draft?.content ?? '');
  }, [content, docKind, scope]);

  const setDocKind = useCallback((kind: DefinitionDocumentKind) => {
    if (kind === docKind) {
      return;
    }
    switchTarget(kind, scope);
  }, [docKind, scope, switchTarget]);

  const setScope = useCallback((next: DefinitionScope) => {
    if (next === scope) {
      return;
    }
    switchTarget(docKind, next);
  }, [docKind, scope, switchTarget]);

  const readDocument = useCallback((kind: DefinitionDocumentKind, targetScope: DefinitionScope, keepDraft: boolean) => {
    const { fileName } = DOCUMENTS[kind];
    const requestId = ++loadSeq.current;
    void (async () => {
      setDocLoading(true);
      setValidating(false);
      setSaving(false);
      setValidation(null);
      setSaveResult(null);
      try {
        const doc = kind === 'nextSteps'
          ? await backend.readNextStepsYaml(targetScope)
          : await backend.readRuleYaml(targetScope);
        if (requestId !== loadSeq.current) {
          return;
        }
        setDocReadFailed(false);
        const key = draftKey(targetScope, kind);
        if (!keepDraft) {
          delete draftsRef.current[key];
        }
        setDocPath(doc.path);
        setDocExists(doc.exists);
        const disk = doc.exists ? doc.content : '';
        const draft = keepDraft ? draftsRef.current[key] : undefined;
        loadedRef.current = disk;
        setContent(draft ? draft.content : disk);
        if (!doc.exists && !draft) {
          show(`No ${fileName} in the ${targetScope} scope yet — starting from an empty document.`, 'info');
        }
      } catch (err) {
        if (requestId !== loadSeq.current) {
          return;
        }
        setDocReadFailed(true);
        show(`Cannot read the ${targetScope} ${fileName}: ${errorText(err)}`, 'error');
      } finally {
        if (requestId === loadSeq.current) {
          setDocLoading(false);
        }
      }
    })();
  }, [show]);

  // Reload when the target changes: the editor must never show one scope's
  // document while a Save would write it into the other.
  useEffect(() => {
    readDocument(docKind, scope, true);
  }, [docKind, readDocument, scope]);

  const loadDocument = useCallback(() => {
    readDocument(docKind, scope, false);
  }, [docKind, readDocument, scope]);

  const insertTemplate = useCallback(() => {
    const template = DOCUMENTS[docKind].template;
    setContent((current) => (current.trim() === '' ? template : `${current}\n${template}`));
    setValidation(null);
  }, [docKind]);

  const validate = useCallback(() => {
    const requestTarget = loadSeq.current;
    void (async () => {
      setValidating(true);
      try {
        const verdict = docKind === 'nextSteps'
          ? await backend.validateNextStepsYaml(content)
          : await backend.validateRuleYaml(content);
        if (requestTarget !== loadSeq.current) {
          return;
        }
        setValidation(verdict);
        show(
          verdict.valid
            ? `Document is valid: ${validationCountLabel(docKind, verdict)} would load.`
            : `Document is not valid: ${verdict.diagnostics?.length ?? 0} problem(s) — see the verdict.`,
          verdict.valid ? 'success' : 'warning',
        );
      } catch (err) {
        if (requestTarget !== loadSeq.current) {
          return;
        }
        show(`Validation failed: ${errorText(err)}`, 'error');
      } finally {
        if (requestTarget === loadSeq.current) {
          setValidating(false);
        }
      }
    })();
  }, [content, docKind, show]);

  const save = useCallback(() => {
    const requestTarget = loadSeq.current;
    void (async () => {
      setSaving(true);
      try {
        const result = docKind === 'nextSteps'
          ? await backend.saveNextStepsYaml(content, scope)
          : await backend.saveRuleYaml(content, scope);
        if (requestTarget !== loadSeq.current) {
          return;
        }
        setSaveResult(result);
        if (result.saved) {
          loadedRef.current = content;
          delete draftsRef.current[draftKey(scope, docKind)];
          setDocExists(true);
          show(`Saved ${result.path} (${result.bytes} bytes)`, 'success');
          options.onSaved();
        } else {
          setValidation(result.validation);
          show('Save refused: the document is not valid — see the diagnostics.', 'warning');
        }
      } catch (err) {
        if (requestTarget !== loadSeq.current) {
          return;
        }
        show(`Cannot save: ${errorText(err)}`, 'error');
      } finally {
        if (requestTarget === loadSeq.current) {
          setSaving(false);
        }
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
    docReadFailed,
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
