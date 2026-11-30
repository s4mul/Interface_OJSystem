import { useEffect, useRef } from 'react'
import { Annotation, Compartment, EditorState, Transaction } from '@codemirror/state'
import { EditorView, drawSelection, highlightActiveLine, highlightActiveLineGutter, keymap, lineNumbers, placeholder } from '@codemirror/view'
import { defaultKeymap, history, historyKeymap } from '@codemirror/commands'
import { bracketMatching, indentOnInput, indentUnit } from '@codemirror/language'
import { cpp } from '@codemirror/lang-cpp'
import { java } from '@codemirror/lang-java'
import { python } from '@codemirror/lang-python'
import { oneDark } from '@codemirror/theme-one-dark'
import './CodeEditor.css'

const externalValue = Annotation.define()
const languageSupport = (language) => language === 'Python' ? python() : language === 'Java' ? java() : cpp()
const editability = (disabled) => [
  EditorState.readOnly.of(disabled),
  EditorView.editable.of(!disabled),
  EditorView.contentAttributes.of({ 'aria-readonly': String(disabled), 'aria-disabled': String(disabled) }),
]

// 코드는 부모의 source 상태가 소유하고, 이 컴포넌트는 편집·문법 강조만 담당한다.
export default function CodeEditor({ value, onChange, language, disabled = false }) {
  const host = useRef(null)
  const editor = useRef(null)
  const initial = useRef({ value, language, disabled })
  const change = useRef(onChange)

  useEffect(() => { change.current = onChange }, [onChange])

  useEffect(() => {
    const syntax = new Compartment()
    const access = new Compartment()
    const first = initial.current
    const view = new EditorView({
      parent: host.current,
      state: EditorState.create({
        doc: first.value,
        extensions: [
          lineNumbers(), highlightActiveLineGutter(), highlightActiveLine(), drawSelection(),
          history(), keymap.of([...defaultKeymap, ...historyKeymap]),
          bracketMatching(), indentOnInput(), indentUnit.of('    '), EditorState.tabSize.of(4),
          placeholder('코드를 입력하세요'), oneDark,
          syntax.of(languageSupport(first.language)), access.of(editability(first.disabled)),
          EditorView.contentAttributes.of({
            id: 'source', 'aria-labelledby': 'source-label', 'aria-multiline': 'true',
            spellcheck: 'false', autocapitalize: 'off', autocorrect: 'off',
          }),
          EditorView.updateListener.of((update) => {
            if (update.docChanged && !update.transactions.some((transaction) => transaction.annotation(externalValue))) {
              change.current(update.state.doc.toString())
            }
          }),
        ],
      }),
    })
    editor.current = { view, syntax, access }
    // StrictMode 재마운트와 화면 이탈 때 DOM·리스너를 함께 정리한다.
    return () => { view.destroy(); editor.current = null }
  }, [])

  useEffect(() => {
    const current = editor.current
    if (current) current.view.dispatch({ effects: current.syntax.reconfigure(languageSupport(language)) })
  }, [language])

  useEffect(() => {
    const current = editor.current
    if (current) current.view.dispatch({ effects: current.access.reconfigure(editability(disabled)) })
  }, [disabled])

  useEffect(() => {
    const view = editor.current?.view
    // 입력값의 React 반영 때 문서를 다시 만들지 않아 IME·커서·되돌리기를 유지한다.
    if (view && view.state.doc.toString() !== value) {
      view.dispatch({
        changes: { from: 0, to: view.state.doc.length, insert: value },
        annotations: [externalValue.of(true), Transaction.addToHistory.of(false)],
      })
    }
  }, [value])

  return <div className="submission-code-editor" data-disabled={disabled || undefined} ref={host} />
}
