import { EditorState, Compartment, Transaction } from '@codemirror/state';
import {
  EditorView,
  Decoration,
  lineNumbers,
  highlightActiveLine,
  keymap,
  drawSelection,
  highlightSpecialChars,
} from '@codemirror/view';
import { history, historyKeymap, defaultKeymap, isolateHistory } from '@codemirror/commands';
import {
  bracketMatching,
  indentOnInput,
  syntaxHighlighting,
  HighlightStyle,
  syntaxTree,
} from '@codemirror/language';
import { javascript, localCompletionSource } from '@codemirror/lang-javascript';
import { json } from '@codemirror/lang-json';
import { diagnosticCount, lintGutter, linter, lintKeymap } from '@codemirror/lint';
import {
  autocompletion,
  completionKeymap,
  closeBrackets,
  closeBracketsKeymap,
  type CompletionContext,
} from '@codemirror/autocomplete';
import { search, searchKeymap } from '@codemirror/search';
import { tags } from '@lezer/highlight';

const colors = HighlightStyle.define([
  { tag: tags.comment, color: 'var(--code-comment)', fontStyle: 'italic' },
  { tag: [tags.keyword, tags.operatorKeyword], color: 'var(--code-keyword)' },
  { tag: tags.string, color: 'var(--code-string)' },
  { tag: [tags.number, tags.bool, tags.null], color: 'var(--code-number)' },
  { tag: [tags.propertyName, tags.function(tags.variableName)], color: 'var(--code-property)' },
]);

const keywords = [
  'input',
  'return',
  'const',
  'let',
  'if',
  'else',
  'for',
  'of',
  'try',
  'catch',
  'throw',
  'Error',
  'JSON',
  'Math',
  'Number',
  'Array',
  'Object',
  'String',
  'Boolean',
  'Map',
  'Set',
  'Date',
  'RegExp',
  'true',
  'false',
  'null',
];

function completion(fields: (path: string[]) => string[]) {
  return (ctx: CompletionContext) => {
    if (/Comment|String|TemplateString/.test(syntaxTree(ctx.state).resolveInner(ctx.pos, -1).name))
      return null;
    const member = ctx.matchBefore(/\binput(?:(?:\??\.[\w$]+)|(?:\[\d+\]))*\??\.[\w$]*$/);
    if (member) {
      const parts = member.text
        .replace(/\[(\d+)\]/g, '.$1')
        .replaceAll('?', '')
        .split('.');
      const word = parts.pop()!;
      return {
        from: ctx.pos - word.length,
        options: fields(parts.slice(1)).map((label) => ({ label, type: 'property' })),
      };
    }
    const word = ctx.matchBefore(/[\w$]+/);
    if (!word && !ctx.explicit) return null;
    const from = word?.from ?? ctx.pos;
    if (ctx.state.sliceDoc(Math.max(0, from - 1), from) === '.') return null;
    return {
      from,
      options: keywords.map((label) => ({
        label,
        type: label === 'input' ? 'variable' : 'keyword',
      })),
    };
  };
}

export class CodePane {
  public readonly view: EditorView;
  private readonly edit = new Compartment();

  public constructor(
    parent: HTMLElement,
    label: string,
    source: string,
    editable: boolean,
    change: (source: string) => void,
    fields?: (path: string[]) => string[],
    position?: (text: string) => void,
  ) {
    this.view = new EditorView({
      parent,
      doc: source,
      extensions: [
        this.edit.of(this.access(editable)),
        EditorView.contentAttributes.of({ 'aria-label': label, spellcheck: 'false' }),
        EditorView.lineWrapping,
        lineNumbers(),
        highlightSpecialChars(),
        drawSelection(),
        history(),
        bracketMatching(),
        indentOnInput(),
        editable || fields ? highlightActiveLine() : [],
        EditorState.tabSize.of(2),
        fields
          ? EditorView.decorations.compute(['doc'], ({ doc }) => {
              const guides = Decoration.mark({ class: 'indent-guides' });
              const ranges = [];
              for (let n = 1; n <= doc.lines; n++) {
                const line = doc.line(n);
                const prefix = /^[ \t]+/.exec(line.text)?.[0];
                if (prefix) ranges.push(guides.range(line.from, line.from + prefix.length));
              }
              return Decoration.set(ranges);
            })
          : [],
        closeBrackets(),
        search({ top: true }),
        keymap.of([
          ...closeBracketsKeymap,
          ...completionKeymap,
          ...searchKeymap,
          ...historyKeymap,
          ...lintKeymap,
          ...defaultKeymap.filter((binding) => binding.key !== 'Mod-Enter'),
        ]),
        syntaxHighlighting(colors),
        fields
          ? [
              javascript(),
              autocompletion({ override: [completion(fields), localCompletionSource] }),
            ]
          : json(),
        editable || fields
          ? [
              lintGutter(),
              linter((view) => {
                const errors: { from: number; to: number; severity: 'error'; message: string }[] =
                  [];
                syntaxTree(view.state).iterate({
                  enter(node) {
                    if (node.type.isError && errors.length < 20)
                      errors.push({
                        from: node.from,
                        to: node.to,
                        severity: 'error',
                        message:
                          'Check ' +
                          (fields ? 'JavaScript' : 'JSON') +
                          ' syntax at line ' +
                          view.state.doc.lineAt(node.from).number,
                      });
                  },
                });
                return errors;
              }),
            ]
          : [],
        EditorView.updateListener.of((update) => {
          if (update.docChanged) change(update.state.doc.toString());
          if (
            position &&
            (update.selectionSet ||
              update.docChanged ||
              diagnosticCount(update.startState) !== diagnosticCount(update.state))
          ) {
            const head = update.state.selection.main.head,
              line = update.state.doc.lineAt(head);
            position('Ln ' + line.number + ', Col ' + (head - line.from + 1));
          }
        }),
      ],
    });
  }

  private access(editable: boolean) {
    return [EditorState.readOnly.of(!editable), EditorView.editable.of(editable)];
  }

  public setEditable(editable: boolean) {
    this.view.dispatch({ effects: this.edit.reconfigure(this.access(editable)) });
  }

  public replace(value: string, record = true) {
    const { doc, selection } = this.view.state;
    if (doc.toString() === value) return;
    this.view.dispatch({
      changes: { from: 0, to: doc.length, insert: value },
      selection: { anchor: Math.min(selection.main.head, value.length) },
      annotations: [Transaction.addToHistory.of(record), isolateHistory.of('full')],
    });
  }

  public destroy() {
    this.view.destroy();
  }
}
