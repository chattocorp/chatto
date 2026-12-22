/** Lexical Isabelle/Isar highlighting for message fences and both composers.
 * Highlight.js has no Isabelle grammar. This one follows the outer syntax in
 * https://isabelle.in.tum.de/doc/isar-ref.pdf and common HOL inner syntax. It
 * decorates source only: it does not parse theories or replace symbols such as
 * `\<forall>`. Theories can define commands, which stay plain.
 */
import type { LanguageFn, Mode } from 'highlight.js';

/** Cartouche delimiters, as Isabelle symbols or Unicode. */
const OPEN = /\\<open>|‹/;
const CLOSE = /\\<close>|›/;

/** A name can contain primes, qualifiers, Greek letters and named symbols. */
const NAME =
  /(?:[A-Za-zα-ωΑ-Ω]|\\<(?!open>|close>)[A-Za-z]+>)(?:[\w'α-ωΑ-Ω]|\.(?=[A-Za-z])|\\<(?!open>|close>)\^?[A-Za-z]+>)*/;

/** Names keep primes and qualifiers, so `simp'` and `list.simps` are not keywords. */
const KEYWORD_PATTERN = /[A-Za-z][\w']*(?:\.[A-Za-z][\w']*)*/.source;

/** Words that can follow a command directly in place of a name. */
const NOT_A_NAME = /(?!(?:assumes|shows|fixes|obtains|includes|notes|defines|begin|where|and)\b)/;

const isabelle: LanguageFn = (hljs) => {
  // Comments nest. `(*)` is the multiplication function, not a comment.
  const comment = hljs.COMMENT(/\(\*(?!\))/, /\*\)/, { contains: ['self'] });

  const prose: Mode = {
    scope: 'comment',
    begin: OPEN,
    end: CLOSE,
    contains: [{ begin: OPEN, end: CLOSE, contains: ['self'] }],
    endsParent: true
  };

  const shared: Mode[] = [
    comment,
    // `\<comment> ‹…›` is a comment in both outer and inner syntax.
    {
      begin: /(?:\\<comment>|—)(?=\s*(?:\\<open>|‹))/,
      beginScope: 'comment',
      end: /(?!)/,
      contains: [prose]
    },
    // Consume primed names whole, so `x'a` does not contain a type variable.
    { match: /\b[A-Za-z]\w*'[\w']*/ },
    { scope: 'type', match: /'[A-Za-z][\w']*/ },
    { scope: 'variable', match: /\?'?[A-Za-z][\w']*/ },
    { scope: 'number', match: /\b\d+(?:\.\d+)?\b/ }
  ];

  const inner: Mode[] = [
    // HOL string literals: `''text''`.
    { scope: 'string', begin: /''/, end: /''/ },
    ...shared,
    // Quantifiers and connectives carry the structure of a proposition.
    {
      scope: 'keyword',
      match:
        /\\<(?:forall|exists|nexists|lambda|And|Longrightarrow|longrightarrow|longleftrightarrow|and|or|not)>|[∀∃∄λ⋀⟹⟶⟷∧∨¬]|==>|-->|<->|\/\\|\\\//
    },
    { scope: 'operator', match: /=>|::|~=|<=|>=|[⇒∷≠≤≥≡∈∉⊆⊂∪∩∘×=<>]/ },
    { scope: 'symbol', match: /\\<(?!open>|close>)\^?[A-Za-z]+>/ },
    { match: /\\"/ }
  ];

  const innerKeywords = {
    $pattern: KEYWORD_PATTERN,
    keyword: 'if then else let in case of SOME THE LEAST ALL EX',
    literal: 'True False undefined',
    type: 'bool nat int rat real complex char string list set option prop unit'
  };

  const quoted = (delimiter: RegExp): Mode => ({
    scope: 'string',
    begin: delimiter,
    end: delimiter,
    keywords: innerKeywords,
    contains: inner
  });

  return {
    name: 'Isabelle',
    aliases: ['isar', 'thy'],
    keywords: {
      $pattern: KEYWORD_PATTERN,
      keyword: [
        // Theory structure and specifications
        'theory imports keywords abbrevs begin end context locale class instance instantiation',
        'interpretation global_interpretation sublocale subclass bundle unbundle experiment',
        'definition abbreviation fun function termination primrec primcorec partial_function',
        'datatype codatatype record typedef type_synonym typedecl consts axiomatization',
        'inductive inductive_set coinductive coinductive_set overloading',
        'lift_definition quotient_type quotient_definition setup_lifting',
        'notation no_notation type_notation syntax translations declare lemmas named_theorems',
        'hide_const hide_type hide_fact private qualified method ML ML_file ML_val setup',
        // Statements
        'theorem lemma corollary proposition schematic_goal',
        'assumes shows fixes obtains defines notes includes constrains',
        'and where for is if when in infix infixl infixr binder',
        // Proofs
        'proof qed by apply done sorry oops defer prefer back subgoal premises',
        'have show hence thus obtain fix assume presume define let note case consider next',
        'then from with using unfolding supply moreover ultimately also finally',
        // Diagnostics
        'value term typ thm find_theorems find_consts print_theorems export_code',
        'nitpick quickcheck sledgehammer try try0'
      ]
        .join(' ')
        .split(' '),
      built_in: [
        'auto simp simp_all blast fast force fastforce best metis meson smt argo arith linarith',
        'presburger algebra iprover clarsimp clarify safe standard',
        'induct induction coinduct coinduction cases rule erule drule frule intro elim dest',
        'subst unfold fold insert assumption eval transfer unfold_locales intro_classes',
        'induct_tac case_tac rule_tac erule_tac drule_tac frule_tac rename_tac'
      ]
        .join(' ')
        .split(' '),
      type: innerKeywords.type
    },
    contains: [
      // Document text is prose, not logic.
      {
        begin:
          /\b(?:chapter|section|subsection|subsubsection|paragraph|subparagraph|text|txt|text_raw)(?=\s*(?:\(in\s[^)]*\)\s*)?(?:\\<open>|‹))/,
        beginScope: 'keyword',
        end: /(?!)/,
        contains: [prose]
      },
      // Declared names, after an optional `(in locale)` target or type arguments.
      {
        match: [
          /\b(?:theorem|lemma|corollary|proposition|schematic_goal|lemmas|definition|abbreviation|fun|function|primrec|primcorec|inductive|inductive_set|coinductive|coinductive_set|lift_definition)/,
          /\s+(?:\(in\s[^)]*\)\s*)?/,
          NOT_A_NAME,
          NAME
        ],
        scope: { 1: 'keyword', 4: 'title.function' }
      },
      {
        match: [
          /\b(?:theory|locale|class|datatype|codatatype|record|typedef|type_synonym|typedecl|quotient_type)/,
          /\s+(?:\([^)]*\)\s*|'[A-Za-z][\w']*\s+)?/,
          NOT_A_NAME,
          NAME
        ],
        scope: { 1: 'keyword', 4: 'title.class' }
      },
      ...shared,
      quoted(/"/),
      quoted(/`/),
      {
        scope: 'string',
        begin: OPEN,
        end: CLOSE,
        keywords: innerKeywords,
        contains: [...inner, 'self']
      }
    ]
  };
};

export default isabelle;
