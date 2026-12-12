import { HttpClient, HttpErrorResponse } from '@angular/common/http';
import { ChangeDetectionStrategy, Component, DestroyRef, ElementRef, computed, effect, inject, signal, viewChild } from '@angular/core';
import { ActivatedRoute, Router } from '@angular/router';
import { Editor, Extension, Mark, Node } from '@tiptap/core';
import Paragraph from '@tiptap/extension-paragraph';
import TextAlign from '@tiptap/extension-text-align';
import Underline from '@tiptap/extension-underline';
import { Plugin, PluginKey } from '@tiptap/pm/state';
import { Decoration, DecorationSet, EditorView } from '@tiptap/pm/view';
import StarterKit from '@tiptap/starter-kit';
import { firstValueFrom } from 'rxjs';
import { AppStateService, ManuscriptOutline, SectionNode, Work } from './app-state.service';
import { clearLocalDraft, loadLocalDraft, saveLocalDraft } from './draft-store';
import {
  BreakType,
  ChapterOpeningConfig,
  DEFAULT_CHAPTER_OPENING,
  DEFAULT_PAGE_LAYOUT,
  EditorialTemplate,
  LayoutScope,
  LayoutService,
  PageLayout,
  VerticalAlignment,
  clonePageLayout,
  validateLayoutMargins,
} from './layout.service';
import { DictionaryTerm, ManuscriptReviewJob, ReviewCategory, ReviewMatch, ReviewPreferences, ReviewService, StyleEditorialReport, StyleReviewPattern } from './review.service';

const reviewPluginKey = new PluginKey<DecorationSet>('review-highlights');
const sourceHighlightPluginKey = new PluginKey<DecorationSet>('source-highlight');

const SourceHighlightExtension = Extension.create({
  name: 'sourceHighlight',
  addProseMirrorPlugins() {
    return [new Plugin({
      key: sourceHighlightPluginKey,
      state: {
        init: () => DecorationSet.empty,
        apply(tr, old) {
          const next = tr.getMeta(sourceHighlightPluginKey) as DecorationSet | undefined;
          return next ?? old.map(tr.mapping, tr.doc);
        },
      },
      props: { decorations: (state) => sourceHighlightPluginKey.getState(state) },
    })];
  },
});

const ReviewHighlightExtension = Extension.create({
  name: 'reviewHighlights',
  addProseMirrorPlugins() {
    return [
      new Plugin({
        key: reviewPluginKey,
        state: {
          init: () => DecorationSet.empty,
          apply(tr, old) {
            const next = tr.getMeta(reviewPluginKey) as DecorationSet | undefined;
            return next ?? old.map(tr.mapping, tr.doc);
          },
        },
        props: {
          decorations(state) {
            return reviewPluginKey.getState(state);
          },
        },
      }),
    ];
  },
});

const paginationPluginKey = new PluginKey<DecorationSet>('pagination');

const DocLayoutAttrs = Extension.create({
  name: 'docLayoutAttrs',
  addGlobalAttributes() {
    return [
      {
        types: ['doc'],
        attributes: {
          sectionLayout: { default: null },
          templateId: { default: null },
          templateName: { default: null },
        },
      },
    ];
  },
});

const OrderedListStyling = Extension.create({
  name: 'orderedListStyling',
  addGlobalAttributes() {
    return [
      {
        types: ['orderedList'],
        attributes: {
          listStyleType: {
            default: 'decimal',
            parseHTML: (el) => el.getAttribute('data-list-style') || 'decimal',
            renderHTML: (attrs) => ({ 'data-list-style': attrs['listStyleType'] || 'decimal' }),
          },
          separator: {
            default: '.',
            parseHTML: (el) => el.getAttribute('data-separator') || '.',
            renderHTML: (attrs) => ({ 'data-separator': attrs['separator'] || '.' }),
          },
          start: {
            default: 1,
            parseHTML: (el) => {
              const raw = el.getAttribute('start');
              const n = raw ? Number.parseInt(raw, 10) : 1;
              return Number.isFinite(n) && n >= 1 ? n : 1;
            },
            renderHTML: (attrs) => {
              const start = Math.max(1, Number(attrs['start']) || 1);
              const listType = attrs['listStyleType'] || 'decimal';
              const sep = String(attrs['separator'] || '.').replace(/'/g, '');
              return {
                ...(start > 1 ? { start: String(start) } : {}),
                style: `--bl-list-start: ${start}; --bl-list-type: ${listType}; --bl-list-sep: '${sep}';`,
              };
            },
          },
        },
      },
    ];
  },
});

const EditorialBreakNode = Node.create({
  name: 'editorialBreak',
  group: 'block',
  atom: true,
  selectable: true,
  addAttributes() {
    return {
      breakType: { default: 'page' },
      templateId: { default: null },
      templateName: { default: null },
      layout: { default: null },
    };
  },
  parseHTML() {
    return [{ tag: 'div[data-editorial-break]' }];
  },
  renderHTML({ HTMLAttributes }) {
    const bt = HTMLAttributes['breakType'] || 'page';
    const labelMap: Record<string, string> = {
      page: 'Quebra de página',
      continuous: 'Quebra de seção (contínua)',
      'next-page': 'Quebra de seção (próxima página)',
      'odd-page': 'Quebra de seção (página ímpar)',
      'even-page': 'Quebra de seção (página par)',
    };
    const tpl = HTMLAttributes['templateName'] ? ` · ${HTMLAttributes['templateName']}` : '';
    return [
      'div',
      {
        'data-editorial-break': bt,
        'data-label': (labelMap[bt] || 'Quebra de página') + tpl,
        class: 'editorial-break-marker',
        contenteditable: 'false',
      },
    ];
  },
});

const PaginationExtension = Extension.create({
  name: 'pagination',
  addProseMirrorPlugins() {
    return [
      new Plugin({
        key: paginationPluginKey,
        state: {
          init: () => DecorationSet.empty,
          apply(tr, old) {
            const next = tr.getMeta(paginationPluginKey) as DecorationSet | undefined;
            return next ?? old.map(tr.mapping, tr.doc);
          },
        },
        props: {
          decorations(state) {
            return paginationPluginKey.getState(state);
          },
        },
      }),
    ];
  },
});

type LiteraryStyle = 'body' | 'first-paragraph' | 'subtitle' | 'epigraph' | 'quote' | 'letter' | 'poem';

const IndentedParagraph = Paragraph.extend({
  addAttributes() {
    return {
      ...this.parent?.(),
      indent: {
        default: true,
        parseHTML: (element: HTMLElement) => element.getAttribute('data-indent') !== 'false',
        renderHTML: (attributes: { indent?: boolean }) =>
          attributes.indent === false ? { 'data-indent': 'false' } : {},
      },
      literaryStyle: {
        default: 'body',
        parseHTML: (element: HTMLElement) => element.getAttribute('data-literary-style') || 'body',
        renderHTML: (attributes: { literaryStyle?: string }) =>
          attributes.literaryStyle && attributes.literaryStyle !== 'body'
            ? { 'data-literary-style': attributes.literaryStyle }
            : {},
      },
      fontFamily: {
        default: null,
        parseHTML: (element: HTMLElement) => element.style.fontFamily || null,
        renderHTML: (attributes: { fontFamily?: string | null }) =>
          attributes.fontFamily ? { style: `font-family: ${attributes.fontFamily}` } : {},
      },
      fontSizePt: {
        default: null,
        parseHTML: (element: HTMLElement) => {
          const fs = element.style.fontSize;
          return fs && fs.endsWith('pt') ? Number(fs.slice(0, -2)) : null;
        },
        renderHTML: (attributes: { fontSizePt?: number | null }) =>
          attributes.fontSizePt ? { style: `font-size: ${attributes.fontSizePt}pt` } : {},
      },
      textColor: {
        default: null,
        parseHTML: (element: HTMLElement) => element.style.color || null,
        renderHTML: (attributes: { textColor?: string | null }) =>
          attributes.textColor ? { style: `color: ${attributes.textColor}` } : {},
      },
      customStyleId: {
        default: null,
        parseHTML: (element: HTMLElement) => element.getAttribute('data-custom-style') || null,
        renderHTML: (attributes: { customStyleId?: string | null }) =>
          attributes.customStyleId ? { 'data-custom-style': attributes.customStyleId } : {},
      },
      lineHeight: {
        default: null,
        parseHTML: (element: HTMLElement) => {
          const lh = element.style.lineHeight;
          const n = lh ? Number(lh) : NaN;
          return Number.isFinite(n) && n > 0 ? n : null;
        },
        renderHTML: (attributes: { lineHeight?: number | null }) =>
          attributes.lineHeight ? { style: `line-height: ${attributes.lineHeight}` } : {},
      },
      spaceAfterPt: {
        default: null,
        parseHTML: (element: HTMLElement) => {
          const mb = element.style.marginBottom;
          if (mb && mb.endsWith('pt')) return Number(mb.slice(0, -2));
          if (mb && mb.endsWith('rem')) return Number(mb.slice(0, -3)) * 12;
          return null;
        },
        renderHTML: (attributes: { spaceAfterPt?: number | null }) =>
          attributes.spaceAfterPt !== null && attributes.spaceAfterPt !== undefined
            ? { style: `margin-bottom: ${attributes.spaceAfterPt}pt` }
            : {},
      },
      spaceAfterRem: {
        default: null,
        parseHTML: (element: HTMLElement) => {
          const mb = element.style.marginBottom;
          return mb && mb.endsWith('rem') ? Number(mb.slice(0, -3)) : null;
        },
        renderHTML: (attributes: { spaceAfterRem?: number | null; spaceAfterPt?: number | null }) =>
          (attributes.spaceAfterPt === null || attributes.spaceAfterPt === undefined) &&
          attributes.spaceAfterRem !== null && attributes.spaceAfterRem !== undefined
            ? { style: `margin-bottom: ${attributes.spaceAfterRem}rem` }
            : {},
      },
    };
  },
});

const InlineTextStyleMark = Mark.create({
  name: 'inlineTextStyle',
  addAttributes() {
    return {
      fontFamily: {
        default: null,
        parseHTML: (element: HTMLElement) => element.style.fontFamily || null,
        renderHTML: (attributes: { fontFamily?: string | null }) =>
          attributes.fontFamily ? { style: `font-family: ${attributes.fontFamily}` } : {},
      },
      fontSizePt: {
        default: null,
        parseHTML: (element: HTMLElement) => {
          const fs = element.style.fontSize;
          return fs && fs.endsWith('pt') ? Number(fs.slice(0, -2)) : null;
        },
        renderHTML: (attributes: { fontSizePt?: number | null }) =>
          attributes.fontSizePt ? { style: `font-size: ${attributes.fontSizePt}pt` } : {},
      },
      color: {
        default: null,
        parseHTML: (element: HTMLElement) => element.style.color || null,
        renderHTML: (attributes: { color?: string | null }) =>
          attributes.color ? { style: `color: ${attributes.color}` } : {},
      },
    };
  },
  parseHTML() {
    return [{ tag: 'span[style]' }];
  },
  renderHTML({ HTMLAttributes }) {
    return ['span', HTMLAttributes, 0];
  },
});

const TextHighlightMark = Mark.create({
  name: 'textHighlight',
  addAttributes() {
    return {
      color: {
        default: '#fff176',
        parseHTML: (element: HTMLElement) => element.getAttribute('data-highlight-color') || element.style.backgroundColor || '#fff176',
        renderHTML: (attributes: { color?: string }) => attributes.color
          ? { 'data-highlight-color': attributes.color, style: `background-color: ${attributes.color}` }
          : {},
      },
    };
  },
  parseHTML() {
    return [{ tag: 'mark' }, { tag: 'span[data-highlight-color]' }];
  },
  renderHTML({ HTMLAttributes }) {
    return ['mark', HTMLAttributes, 0];
  },
});

const FootnoteNode = Node.create({
  name: 'footnote',
  group: 'inline',
  inline: true,
  atom: true,
  addAttributes() {
    return {
      id: { default: '' },
      text: { default: '' },
    };
  },
  parseHTML() {
    return [{ tag: 'sup[data-footnote-id]' }];
  },
  renderHTML({ HTMLAttributes }) {
    return [
      'sup',
      {
        class: 'footnote-ref',
        'data-footnote-id': HTMLAttributes['id'],
        'data-footnote-text': HTMLAttributes['text'],
        title: HTMLAttributes['text'] || 'Nota de rodapé',
      },
      '*',
    ];
  },
});

type RunningSlotContent = 'none' | 'workTitle' | 'author' | 'chapterTitle' | 'pageNumber' | 'custom';

interface HeaderFooterConfig {
  differentFirstPage: boolean;
  differentOddEven: boolean;
  firstPageHeader: RunningSlotContent;
  firstPageHeaderCustom?: string;
  oddHeader: RunningSlotContent;
  oddHeaderCustom?: string;
  evenHeader: RunningSlotContent;
  evenHeaderCustom?: string;
  headerAlign: 'left' | 'center' | 'right' | 'mirrored';
  headerFontFamily?: string;
  headerFontSizePt?: number;
  headerColor?: string;
  headerBold?: boolean;
  headerItalic?: boolean;
  headerUnderline?: boolean;
  headerUppercase?: boolean;
  footerContent?: RunningSlotContent;
  footerCustom?: string;
  firstPageFooter?: RunningSlotContent;
  firstPageFooterCustom?: string;
  evenFooter?: RunningSlotContent;
  evenFooterCustom?: string;
  footerAlign?: 'left' | 'center' | 'right' | 'mirrored';
  footerFontFamily?: string;
  footerFontSizePt?: number;
  footerColor?: string;
  footerBold?: boolean;
  footerItalic?: boolean;
  footerUnderline?: boolean;
  footerUppercase?: boolean;
  pageNumberPosition: 'none' | 'header' | 'footer';
  pageNumberPrefix: string;
  pageNumberSuffix: string;
  showPageNumberOnFirstPage: boolean;
}

interface PagePreset {
  id: '14x21' | '15.5x23' | '16x23' | 'custom';
  label: string;
  widthCm: number;
  heightCm: number;
  topCm: number;
  bottomCm: number;
  innerCm: number;
  outerCm: number;
  mirrored: boolean;
  headerFooter: HeaderFooterConfig;
}

interface RenderedPageInfo {
  pageNumber: number;
  logicalNumber: number;
  topCss: string;
  widthCm: number;
  heightCm: number;
  topCm: number;
  bottomCm: number;
  leftCm: number;
  rightCm: number;
  layout: PageLayout;
  templateName: string;
  isBlankParity: boolean;
  sectionStartPos: number;
  firstContentPos: number | null;
}

const DEFAULT_HEADER_FOOTER: HeaderFooterConfig = {
  differentFirstPage: true,
  differentOddEven: true,
  firstPageHeader: 'none',
  firstPageHeaderCustom: '',
  oddHeader: 'chapterTitle',
  oddHeaderCustom: '',
  evenHeader: 'workTitle',
  evenHeaderCustom: '',
  headerAlign: 'center',
  headerFontFamily: '',
  headerFontSizePt: 9,
  headerColor: '#666666',
  headerBold: false,
  headerItalic: false,
  headerUnderline: false,
  headerUppercase: false,
  footerContent: 'none',
  footerCustom: '',
  firstPageFooter: 'none',
  firstPageFooterCustom: '',
  evenFooter: 'none',
  evenFooterCustom: '',
  footerAlign: 'center',
  footerFontFamily: '',
  footerFontSizePt: 9,
  footerColor: '#666666',
  footerBold: false,
  footerItalic: false,
  footerUnderline: false,
  footerUppercase: false,
  pageNumberPosition: 'footer',
  pageNumberPrefix: '',
  pageNumberSuffix: '',
  showPageNumberOnFirstPage: false,
};

const PAGE_PRESETS: PagePreset[] = [
  { id: '14x21', label: '14 × 21 cm — Romance / Ficção (padrão editorial)', widthCm: 14, heightCm: 21, topCm: 2, bottomCm: 2, innerCm: 2.2, outerCm: 1.5, mirrored: true, headerFooter: { ...DEFAULT_HEADER_FOOTER } },
  { id: '15.5x23', label: '15,5 × 23 cm — Trade / Geral', widthCm: 15.5, heightCm: 23, topCm: 2.2, bottomCm: 2.2, innerCm: 2.4, outerCm: 1.8, mirrored: true, headerFooter: { ...DEFAULT_HEADER_FOOTER } },
  { id: '16x23', label: '16 × 23 cm — Fantasia / Não ficção', widthCm: 16, heightCm: 23, topCm: 2.5, bottomCm: 2.2, innerCm: 2.5, outerCm: 1.8, mirrored: true, headerFooter: { ...DEFAULT_HEADER_FOOTER } },
];

interface FootnoteItem {
  id: string;
  index: number;
  text: string;
}

type AuthorReferenceType = 'CHARACTER' | 'REAL_PERSON' | 'PLACE' | 'OBJECT' | 'ORGANIZATION' | 'EVENT' | 'OTHER';
interface AuthorReferenceItem {
  id: string;
  type: AuthorReferenceType;
  title: string;
  contentHtml: string;
  contentText: string;
  linkedEntityId: string;
  linkedEntityName: string;
  createdAt: string;
  updatedAt: string;
}
interface AuthorChapterNote {
  id: string;
  sectionId: string;
  sectionTitle: string;
  title: string;
  contentHtml: string;
  contentText: string;
  createdAt: string;
  updatedAt: string;
}

interface TypographyConfig {
  fontFamily: string;
  fontSizePt: number;
  textColor: string;
  lineHeight: number;
  firstLineIndentEm: number;
  paragraphSpacingRem: number;
  defaultTextAlign: 'justify' | 'left' | 'center' | 'right';
}

interface ReusableParagraphStyle {
  id: string;
  name: string;
  fontFamily: string;
  fontSizePt: number;
  textColor: string;
  lineHeight: number;
  firstLineIndentEm: number;
  paragraphSpacingRem: number;
  textAlign: 'justify' | 'left' | 'center' | 'right';
}

const BOOK_FONT_OPTIONS: Array<{ label: string; value: string; note: string }> = [
  { label: 'EB Garamond — Clássica literária', value: "'EB Garamond', Georgia, serif", note: 'Ideal para romances e ficção longa' },
  { label: 'Crimson Pro — Editorial / Sabon', value: "'Crimson Pro', Georgia, serif", note: 'Excelente mancha gráfica em papel 14×21 / 16×23' },
  { label: 'Libre Baskerville — Ficção e Não-ficção', value: "'Libre Baskerville', Georgia, serif", note: 'Ótimo contraste e legibilidade em impressão' },
  { label: 'Lora — Contemporânea equilibrada', value: "'Lora', Georgia, serif", note: 'Boa leitura em papel e tela' },
  { label: 'Source Serif 4 — Editorial moderna', value: "'Source Serif 4', Georgia, serif", note: 'Versátil para ensaios e literatura' },
  { label: 'Spectral — Leitura longa', value: "'Spectral', Georgia, serif", note: 'Desenhada para textos extensos' },
  { label: 'Merriweather — Peso firme', value: "'Merriweather', Georgia, serif", note: 'Boa definição em papéis porosos' },
  { label: 'PT Serif — Clássica versátil', value: "'PT Serif', Georgia, serif", note: 'Equilíbrio entre corpo e notas' },
  { label: 'Cormorant Garamond — Títulos e epígrafes', value: "'Cormorant Garamond', Georgia, serif", note: 'Elegante para aberturas e capítulos' },
  { label: 'Inter — Apoio / Sem serifa', value: "'Inter', system-ui, sans-serif", note: 'Recomendada para subtítulos e elementos técnicos' },
  { label: 'Georgia — Sistema (Local)', value: "Georgia, 'Times New Roman', serif", note: 'Fallback clássico local' },
];

const DEFAULT_BOOK_TYPOGRAPHY: TypographyConfig = {
  fontFamily: "'EB Garamond', Georgia, serif",
  fontSizePt: 11.5,
  textColor: '#1e1c20',
  lineHeight: 1.5,
  firstLineIndentEm: 1.5,
  paragraphSpacingRem: 0,
  defaultTextAlign: 'justify',
};

type EditorCommandId =
  | 'bold' | 'italic' | 'underline' | 'save' | 'undo' | 'redo'
  | 'emdash' | 'lineBreak' | 'pageBreak' | 'paragraph'
  | 'indentFirstLine' | 'noIndent' | 'footnote' | 'bulletList' | 'orderedList'
  | 'heading1' | 'heading2' | 'heading3' | 'clearFormatting'
  | 'alignLeft' | 'alignCenter' | 'alignRight' | 'alignJustify';

type TextCase = 'uppercase' | 'lowercase' | 'title';

interface FormatPainterSnapshot {
  marks: Array<{ name: string; attrs: Record<string, unknown> }>;
  paragraphAttributes: Record<string, unknown>;
}

interface EditorCommand {
  id: EditorCommandId;
  label: string;
  shortcut: string;
  icon: string;
  run: () => void;
}

interface SceneContentResponse {
  sectionId: string;
  manuscriptId: string;
  title: string;
  version: number;
  content: unknown;
}

interface ImportBlock {
  blockId: string;
  page?: number;
  text: string;
}

interface ImportChapterPlan {
  title: string;
  startBlockIndex: number;
  endBlockIndex: number;
}

interface ImportPreviewResponse {
  id: string;
  proposedTitle: string;
  blocks: ImportBlock[];
  chapters: ImportChapterPlan[];
  version: number;
}

@Component({
  selector: 'app-manuscripts-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (!workId()) {
      <section class="manuscripts-list-view" aria-label="Lista de manuscritos">
        <div class="dashboard-heading">
          <div>
            <p class="eyebrow">MANUSCRITOS</p>
            <h1>Suas obras e manuscritos</h1>
          </div>
          <div class="dashboard-heading-actions">
            <button class="btn btn-outline-secondary" type="button" [disabled]="!state.activeWorkspaceId()" (click)="openImportModal()">Importar</button>
            <button class="btn btn-primary" type="button" [disabled]="!state.activeWorkspaceId()" (click)="openCreateWorkModal()">+ Novo</button>
          </div>
        </div>

        @if (!state.activeWorkspaceId()) {
          <div class="dashboard-card empty-work">
            <div><span class="material-symbols-rounded" aria-hidden="true">public</span></div>
            <h3>Nenhum workspace ativo.</h3>
            <p>Crie ou selecione um workspace no menu lateral para gerenciar seus manuscritos.</p>
            <button class="btn btn-primary mt-3" type="button" (click)="state.workspaceModalOpen.set(true)">+ Criar workspace</button>
          </div>
        } @else if (worksLoading()) {
          <div class="dashboard-card" role="status"><p>Carregando manuscritos...</p></div>
        } @else if (worksError()) {
          <div class="dashboard-card manuscripts-error" role="alert">
            <p>{{ worksError() }}</p>
            <button class="btn btn-sm btn-outline-secondary mt-2" type="button" (click)="loadWorks()">Tentar novamente</button>
          </div>
        } @else if (works().length === 0) {
          <div class="dashboard-card empty-work">
            <div><span class="material-symbols-rounded" aria-hidden="true">description</span></div>
            <h3>Nenhum manuscrito neste workspace.</h3>
            <p>Crie seu primeiro manuscrito para começar a estruturar partes, capítulos e cenas.</p>
            <div class="dashboard-heading-actions justify-content-center mt-3">
              <button class="btn btn-outline-secondary" type="button" (click)="openImportModal()">Importar</button>
              <button class="btn btn-primary" type="button" (click)="openCreateWorkModal()">+ Novo</button>
            </div>
          </div>
        } @else {
          <div class="works-grid">
            @for (work of works(); track work.id) {
              <article class="dashboard-card work-card">
                <div class="work-card-meta">
                  <span class="work-genre">{{ work.genre || 'Sem gênero' }}</span>
                  <span class="work-chapters">{{ formatChapterCount(work.chapterCount) }}</span>
                </div>
                <h2>{{ work.title }}</h2>
                <p class="work-authors">
                  @if (work.authors && work.authors.length > 0) {
                    {{ work.authors.join(', ') }}
                  } @else {
                    Autor não informado
                  }
                </p>
                <div class="work-card-actions">
                  <button class="btn btn-sm btn-primary" type="button" (click)="openWork(work.id)">Abrir</button>
                  <button class="btn btn-sm btn-outline-secondary work-card-icon-btn" type="button" aria-label="Duplicar" title="Duplicar manuscrito" (click)="openDuplicateWorkModal(work)">
                    <span class="material-symbols-rounded" aria-hidden="true">content_copy</span>
                  </button>
                  <button class="btn btn-sm btn-outline-danger work-card-icon-btn" type="button" aria-label="Apagar" title="Apagar manuscrito" (click)="openDeleteWorkModal(work)">
                    <span class="material-symbols-rounded" aria-hidden="true">delete</span>
                  </button>
                </div>
              </article>
            }
          </div>
        }
      </section>
    } @else {
      <section class="manuscript-studio" [class.context-hidden]="!contextPanelOpen()" [class.tree-hidden]="!treePanelOpen()" [class.context-expanded]="contextPanelExpanded()" aria-label="Editor de manuscrito">
        @if (treePanelOpen()) {
          <aside class="manuscript-tree" aria-label="Estrutura do manuscrito">
            <div class="tree-header">
              <button class="tree-back-btn" type="button" (click)="backToList()"><span class="material-symbols-rounded" aria-hidden="true">arrow_back</span> Manuscritos</button>
              <p class="eyebrow">ESTRUTURA</p>
              <h2>
                @if (editingWorkTitle()) {
                  <input
                    #workTitleInput
                    type="text"
                    class="work-title-input"
                    aria-label="Nome do manuscrito"
                    maxlength="200"
                    [value]="workTitleInlineDraft()"
                    (input)="workTitleInlineDraft.set($any($event.target).value)"
                    (keydown.enter)="commitWorkTitleEdit()"
                    (keydown.escape)="cancelWorkTitleEdit()"
                    (blur)="commitWorkTitleEdit()" />
                } @else {
                  <button
                    type="button"
                    class="work-title-btn"
                    title="Clique para editar o nome do manuscrito"
                    (click)="startWorkTitleEdit()">{{ activeWork()?.title || 'Manuscrito' }}</button>
                }
              </h2>
              @if (activeWork()?.genre || activeWork()?.authors?.length) {
                <p class="tree-subtitle">{{ activeWork()?.genre }} @if (activeWork()?.authors?.length) { · {{ activeWork()?.authors?.join(', ') }} }</p>
              }
              <div class="tree-actions">
                <button class="btn btn-sm btn-outline-secondary" type="button" (click)="openSectionModal('PART')">+ Parte</button>
                <button class="btn btn-sm btn-outline-secondary" type="button" (click)="openSectionModal('CHAPTER', selectedPartId())">+ Capítulo</button>
              </div>
            </div>

            <div class="tree-body">
              @if (outlineLoading()) {
                <p class="tree-empty" role="status">Carregando estrutura...</p>
              } @else if (outlineError()) {
                <div class="tree-empty" role="alert">
                  <p>{{ outlineError() }}</p>
                  <button class="btn btn-sm btn-outline-secondary" type="button" (click)="loadWorkAndOutline(workId()!)">Tentar novamente</button>
                </div>
              } @else if (outline(); as out) {
                @if (out.parts.length === 0 && out.chapters.length === 0) {
                  <p class="tree-empty">Nenhuma parte ou capítulo ainda. Crie uma parte ou capítulo para começar.</p>
                }
                @for (part of out.parts; track part.id; let pIdx = $index; let pFirst = $first; let pLast = $last) {
                  <div class="tree-group">
                    <div class="tree-row tree-part-row">
                      <button type="button" class="tree-node tree-part" [class.selected]="selectedPartId() === part.id" (click)="selectPart(part)">
                        <span>{{ isCollapsed(part.id) ? '▸' : '▾' }} {{ part.title }}</span>
                      </button>
                      <div class="tree-row-actions">
                        <button type="button" class="tree-inline-action" [disabled]="pFirst || reorderingSection()" [attr.aria-label]="'Mover ' + part.title + ' para cima'" title="Mover parte para cima" (click)="movePart(part, -1); $event.stopPropagation()"><span class="material-symbols-rounded" aria-hidden="true">expand_less</span></button>
                        <button type="button" class="tree-inline-action" [disabled]="pLast || reorderingSection()" [attr.aria-label]="'Mover ' + part.title + ' para baixo'" title="Mover parte para baixo" (click)="movePart(part, 1); $event.stopPropagation()"><span class="material-symbols-rounded" aria-hidden="true">expand_more</span></button>
                        <button type="button" class="tree-inline-add" [attr.aria-label]="'Adicionar capítulo em ' + part.title" title="Adicionar capítulo" (click)="openSectionModal('CHAPTER', part.id)">+</button>
                        <button type="button" class="tree-inline-delete" [attr.aria-label]="'Remover separador ' + part.title" title="Remover separador de parte (mantém capítulos)" (click)="openRemovePartModal(part); $event.stopPropagation()"><span class="material-symbols-rounded" aria-hidden="true">link_off</span></button>
                      </div>
                    </div>
                    @if (!isCollapsed(part.id)) {
                      <div class="tree-children">
                        @if (!part.children || part.children.length === 0) {
                          <p class="tree-empty-sub">Nenhum capítulo nesta parte.</p>
                        } @else {
                          @for (chapter of part.children; track chapter.id; let cFirst = $first; let cLast = $last) {
                            <div class="tree-row tree-chapter-row">
                              <button type="button" class="tree-node tree-chapter" [class.selected]="selectedChapter()?.id === chapter.id" (click)="selectChapter(chapter, part)">
                                <span class="material-symbols-rounded tree-chapter-icon" aria-hidden="true">description</span>
                                <span>{{ chapter.title }}</span>
                              </button>
                              <div class="tree-row-actions">
                                <button type="button" class="tree-inline-action" [disabled]="cFirst || reorderingSection()" [attr.aria-label]="'Mover ' + chapter.title + ' para cima'" title="Mover capítulo para cima" (click)="moveChapter(chapter, part, -1); $event.stopPropagation()"><span class="material-symbols-rounded" aria-hidden="true">expand_less</span></button>
                                <button type="button" class="tree-inline-action" [disabled]="cLast || reorderingSection()" [attr.aria-label]="'Mover ' + chapter.title + ' para baixo'" title="Mover capítulo para baixo" (click)="moveChapter(chapter, part, 1); $event.stopPropagation()"><span class="material-symbols-rounded" aria-hidden="true">expand_more</span></button>
                                <button type="button" class="tree-inline-action" [disabled]="reorderingSection()" [attr.aria-label]="'Mover ' + chapter.title + ' para outra parte'" title="Mover capítulo para outra parte" (click)="openMoveChapterModal(chapter, part); $event.stopPropagation()"><span class="material-symbols-rounded" aria-hidden="true">swap_horiz</span></button>
                                <button type="button" class="tree-inline-delete" [attr.aria-label]="'Excluir ' + chapter.title" title="Excluir capítulo" (click)="openDeleteChapterModal(chapter); $event.stopPropagation()"><span class="material-symbols-rounded" aria-hidden="true">delete</span></button>
                              </div>
                            </div>
                          }
                        }
                      </div>
                    }
                  </div>
                }
                @for (chapter of out.chapters; track chapter.id; let rFirst = $first; let rLast = $last) {
                  <div class="tree-group">
                    <div class="tree-row tree-chapter-row">
                      <button type="button" class="tree-node tree-chapter" [class.selected]="selectedChapter()?.id === chapter.id" (click)="selectChapter(chapter, null)">
                        <span class="material-symbols-rounded tree-chapter-icon" aria-hidden="true">description</span>
                        <span>{{ chapter.title }}</span>
                      </button>
                      <div class="tree-row-actions">
                        <button type="button" class="tree-inline-action" [disabled]="rFirst || reorderingSection()" [attr.aria-label]="'Mover ' + chapter.title + ' para cima'" title="Mover capítulo para cima" (click)="moveChapter(chapter, null, -1); $event.stopPropagation()"><span class="material-symbols-rounded" aria-hidden="true">expand_less</span></button>
                        <button type="button" class="tree-inline-action" [disabled]="rLast || reorderingSection()" [attr.aria-label]="'Mover ' + chapter.title + ' para baixo'" title="Mover capítulo para baixo" (click)="moveChapter(chapter, null, 1); $event.stopPropagation()"><span class="material-symbols-rounded" aria-hidden="true">expand_more</span></button>
                        <button type="button" class="tree-inline-action" [disabled]="reorderingSection()" [attr.aria-label]="'Mover ' + chapter.title + ' para outra parte'" title="Mover capítulo para uma parte" (click)="openMoveChapterModal(chapter, null); $event.stopPropagation()"><span class="material-symbols-rounded" aria-hidden="true">swap_horiz</span></button>
                        <button type="button" class="tree-inline-delete" [attr.aria-label]="'Excluir ' + chapter.title" title="Excluir capítulo" (click)="openDeleteChapterModal(chapter); $event.stopPropagation()"><span class="material-symbols-rounded" aria-hidden="true">delete</span></button>
                      </div>
                    </div>
                  </div>
                }
              }
            </div>
          </aside>
        }

        <section class="manuscript-workspace" aria-label="Editor de capítulo">
          <header class="editor-heading">
            <div>
              <p class="eyebrow">{{ chapterBreadcrumb() }}</p>
              <div class="chapter-title-row">
                @if (selectedChapter(); as chap) {
                  @if (orderedChapters().length > 1) {
                    <div class="chapter-nav-group" role="group" aria-label="Navegação entre capítulos">
                      <button type="button" class="chapter-nav-btn" aria-label="Capítulo anterior" title="Capítulo anterior" [disabled]="!prevChapter()" (click)="goToPrevChapter()">
                        <span class="material-symbols-rounded" aria-hidden="true">chevron_left</span>
                      </button>
                      <button type="button" class="chapter-nav-btn" aria-label="Próximo capítulo" title="Próximo capítulo" [disabled]="!nextChapter()" (click)="goToNextChapter()">
                        <span class="material-symbols-rounded" aria-hidden="true">chevron_right</span>
                      </button>
                    </div>
                  }
                  @if (editingChapterTitle()) {
                    <input
                      #chapterTitleInput
                      type="text"
                      class="chapter-title-input"
                      aria-label="Nome do capítulo"
                      maxlength="200"
                      [value]="chapterTitleDraft()"
                      (input)="chapterTitleDraft.set($any($event.target).value)"
                      (keydown.enter)="commitChapterTitleEdit()"
                      (keydown.escape)="cancelChapterTitleEdit()"
                      (blur)="commitChapterTitleEdit()" />
                  } @else {
                    <button
                      type="button"
                      class="chapter-title-btn"
                      title="Clique para editar o nome do capítulo"
                      (click)="startChapterTitleEdit()">{{ chap.title }}</button>
                  }
                } @else {
                  <h2>Selecione ou crie um capítulo</h2>
                }
              </div>
              @if (!selectedChapter()) { <p>Escolha um capítulo na árvore estrutural para editar</p> }
            </div>
            <div class="editor-heading-actions">
              <span class="save-indicator" [class.save-draft]="saveStatus() === 'Rascunho'" [class.save-saving]="saveStatus() === 'Salvando...'" [class.save-error]="saveStatus() === 'Falha ao salvar'" data-testid="save-status">● {{ saveStatus() }}</span>
              <button class="btn btn-sm btn-outline-secondary icon-btn autosave-toggle" [class.active]="autosaveEnabled()" type="button" [attr.aria-pressed]="autosaveEnabled()" [attr.aria-label]="autosaveEnabled() ? 'Auto-save: Ativado (clique para desativar)' : 'Auto-save: Desativado (clique para ativar)'" [title]="autosaveEnabled() ? 'Auto-save: Ativado' : 'Auto-save: Desativado'" (click)="toggleAutosave()">
                <span class="material-symbols-rounded" aria-hidden="true">{{ autosaveEnabled() ? 'toggle_on' : 'toggle_off' }}</span>
              </button>
              <button class="btn btn-sm btn-primary save-btn" type="button" [disabled]="!selectedChapter()" (click)="runCommand('save')">
                <span class="material-symbols-rounded" aria-hidden="true">save</span>
                <span>Salvar</span>
              </button>
              <button class="btn btn-sm btn-outline-secondary export-btn" type="button" [disabled]="!manuscriptId()" aria-label="Exportar manuscrito" title="Exportar manuscrito" (click)="openExportModal()">
                <span class="material-symbols-rounded" aria-hidden="true">file_upload</span>
                <span>Exportar</span>
              </button>
              <button class="btn btn-sm btn-outline-secondary icon-btn" type="button" [class.active]="compactToolbarMode()" [attr.aria-pressed]="compactToolbarMode()" [attr.aria-label]="compactToolbarMode() ? 'Expandir barra de formatação' : 'Compactar barra de formatação'" [title]="compactToolbarMode() ? 'Expandir barra de formatação' : 'Compactar barra de formatação'" (click)="toggleCompactToolbarMode()"><span class="material-symbols-rounded" aria-hidden="true">tune</span></button>
              <button class="btn btn-sm btn-outline-secondary icon-btn" type="button" aria-label="Configurações de página" title="Configurações de página e margens" (click)="openPageSettingsModal('margins')"><span class="material-symbols-rounded" aria-hidden="true">settings</span></button>
              <button class="btn btn-sm btn-outline-secondary icon-btn" type="button" [class.active]="treePanelOpen()" [attr.aria-pressed]="treePanelOpen()" [attr.aria-label]="treePanelOpen() ? 'Ocultar estrutura' : 'Estrutura'" [title]="treePanelOpen() ? 'Ocultar estrutura' : 'Mostrar estrutura'" (click)="toggleTreePanel()"><span class="material-symbols-rounded" aria-hidden="true">{{ treePanelOpen() ? 'left_panel_close' : 'left_panel_open' }}</span></button>
              <button class="btn btn-sm btn-outline-secondary icon-btn" type="button" [class.active]="contextPanelOpen()" [attr.aria-pressed]="contextPanelOpen()" [attr.aria-label]="contextPanelOpen() ? 'Ocultar painel contextual' : 'Painel contextual'" [title]="contextPanelOpen() ? 'Ocultar painel contextual' : 'Mostrar painel contextual'" (click)="contextPanelOpen.set(!contextPanelOpen())"><span class="material-symbols-rounded" aria-hidden="true">{{ contextPanelOpen() ? 'right_panel_close' : 'right_panel_open' }}</span></button>
              <button class="btn btn-sm btn-outline-secondary icon-btn" type="button" aria-label="Atalhos" title="Atalhos de teclado" (click)="shortcutsOpen.set(true)"><span class="material-symbols-rounded" aria-hidden="true">keyboard</span></button>
              <button class="btn btn-sm btn-outline-secondary icon-btn" type="button" [class.active]="state.focusMode()" [attr.aria-pressed]="state.focusMode()" [attr.aria-label]="state.focusMode() ? 'Sair do modo foco' : 'Modo foco'" [title]="state.focusMode() ? 'Sair do modo foco' : 'Modo foco'" (click)="toggleFocusMode()"><span class="material-symbols-rounded" aria-hidden="true">{{ state.focusMode() ? 'close_fullscreen' : 'open_in_full' }}</span></button>
            </div>
          </header>

          @if (recoveredDraftNotice()) {
            <p class="editor-notice" data-testid="draft-recovered">{{ recoveredDraftNotice() }}</p>
          }

          <div #editorToolbar class="editor-toolbar" [class.compact-toolbar]="compactToolbarMode()" role="toolbar" aria-label="Ferramentas de formatação" (document:click)="closeToolbarMenusOnOutsideClick($event)">
            <div id="toolbar-clipboard-group" class="toolbar-group toolbar-clipboard-group" [class.compact-open]="compactToolbarGroup() === 'clipboard'" role="group" aria-label="Edição e área de transferência">
              <button type="button" class="toolbar-group-toggle" aria-controls="toolbar-clipboard-group" [attr.aria-expanded]="compactToolbarGroup() === 'clipboard'" (click)="toggleCompactToolbarGroup('clipboard', $event)"><span class="material-symbols-rounded" aria-hidden="true">content_paste</span><span>Edição</span><span class="material-symbols-rounded" aria-hidden="true">expand_more</span></button>
              <div class="toolbar-group-content" [style.left.px]="compactToolbarGroup() === 'clipboard' ? compactToolbarPosition().left : null" [style.top.px]="compactToolbarGroup() === 'clipboard' ? compactToolbarPosition().top : null" [style.max-width.px]="compactToolbarGroup() === 'clipboard' ? compactToolbarPosition().maxWidth : null" [style.max-height.px]="compactToolbarGroup() === 'clipboard' ? compactToolbarPosition().maxHeight : null">
              <div class="clipboard-paste-column">
                <div class="clipboard-paste-split">
                  <button type="button" class="clipboard-paste" aria-label="Colar" title="Colar mantendo a formatação de origem (Ctrl+V)" (click)="pasteFromClipboard('source')"><span class="material-symbols-rounded" aria-hidden="true">content_paste</span><span>Colar</span></button>
                  <button type="button" class="clipboard-paste-options" aria-haspopup="menu" [attr.aria-expanded]="pasteMenuOpen()" aria-label="Opções de colagem" title="Opções de colagem" (click)="toggleToolbarPopup('paste', $event)"><span class="material-symbols-rounded" aria-hidden="true">expand_more</span></button>
                  @if (pasteMenuOpen()) {
                    <div class="clipboard-paste-menu toolbar-palette-menu review-menu shadow" role="menu" aria-label="Opções de colagem" [style.left.px]="toolbarPopupPosition().left" [style.top.px]="toolbarPopupPosition().top" [style.max-height.px]="toolbarPopupPosition().maxHeight">
                      <button type="button" role="menuitem" (click)="pasteMenuOpen.set(false); pasteFromClipboard('source')"><span class="material-symbols-rounded" aria-hidden="true">content_paste</span><span><strong>Manter formatação original</strong><small>Preserva o estilo do texto copiado.</small></span></button>
                      <button type="button" role="menuitem" (click)="pasteMenuOpen.set(false); pasteFromClipboard('merge')"><span class="material-symbols-rounded" aria-hidden="true">format_align_left</span><span><strong>Combinar formatação</strong><small>Usa a fonte e o estilo do manuscrito.</small></span></button>
                      <button type="button" role="menuitem" (click)="pasteMenuOpen.set(false); pastePlainText()"><span class="material-symbols-rounded" aria-hidden="true">format_clear</span><span><strong>Manter somente texto</strong><small>Remove a formatação de origem.</small></span></button>
                    </div>
                  }
                </div>
                <div class="clipboard-history-row" role="group" aria-label="Histórico de edição">
                  @for (command of historyCommands; track command.id) { <button type="button" class="clipboard-history" [attr.aria-label]="command.label" [title]="command.label + ' (' + command.shortcut + ')'" (click)="runCommand(command.id)"><span class="material-symbols-rounded" aria-hidden="true">{{ command.icon }}</span></button> }
                </div>
              </div>
              <div class="clipboard-actions-column">
                <button type="button" class="clipboard-cut" aria-label="Recortar seleção" title="Recortar (Ctrl+X)" (click)="cutSelection()"><span class="material-symbols-rounded" aria-hidden="true">content_cut</span></button>
                <button type="button" class="clipboard-copy" aria-label="Copiar seleção" title="Copiar (Ctrl+C)" (click)="copySelection()"><span class="material-symbols-rounded" aria-hidden="true">content_copy</span></button>
                <button type="button" class="clipboard-painter" [class.active]="formatPainterArmed()" [attr.aria-pressed]="formatPainterArmed()" aria-label="Pincel de formatação" title="Pincel de formatação: copiar Ctrl+Alt+C, aplicar Ctrl+Alt+V; Esc cancela" (click)="toggleFormatPainter()"><span class="material-symbols-rounded" aria-hidden="true">brush</span></button>
              </div>
              </div>
            </div>
            <span class="toolbar-divider" aria-hidden="true"></span>
            <div id="toolbar-font-group" class="toolbar-group toolbar-font-group" [class.compact-open]="compactToolbarGroup() === 'font'" role="group" aria-label="Fonte e caracteres">
              <button type="button" class="toolbar-group-toggle" aria-controls="toolbar-font-group" [attr.aria-expanded]="compactToolbarGroup() === 'font'" (click)="toggleCompactToolbarGroup('font', $event)"><span class="material-symbols-rounded" aria-hidden="true">text_fields</span><span>Fonte</span><span class="material-symbols-rounded" aria-hidden="true">expand_more</span></button>
              <div class="toolbar-group-content" [style.left.px]="compactToolbarGroup() === 'font' ? compactToolbarPosition().left : null" [style.top.px]="compactToolbarGroup() === 'font' ? compactToolbarPosition().top : null" [style.max-width.px]="compactToolbarGroup() === 'font' ? compactToolbarPosition().maxWidth : null" [style.max-height.px]="compactToolbarGroup() === 'font' ? compactToolbarPosition().maxHeight : null">
              <div class="toolbar-font-row">
                <select class="toolbar-select toolbar-font-select" aria-label="Fonte do texto" title="Fonte do texto selecionado" [value]="activeInlineFontFamily()" (change)="applyInlineFontFamily($any($event.target).value)">
                  <option value="" disabled>Fonte do texto</option>
                  @for (font of bookFontOptions; track font.value) { <option [value]="font.value">{{ font.label.split(' — ')[0] }}</option> }
                </select>
                <select class="toolbar-select toolbar-size-select" aria-label="Tamanho da fonte" title="Tamanho da fonte (pt)" [value]="activeInlineFontSizePt()" (change)="applyInlineFontSize($any($event.target).value)">
                  <option value="" disabled>Tamanho da fonte</option>
                  @for (sz of toolbarFontSizes; track sz) { <option [value]="sz">{{ sz }} pt</option> }
                </select>
              </div>
                <div class="toolbar-font-row toolbar-color-row">
                <div class="toolbar-color-split">
                  <button type="button" class="toolbar-color-apply" aria-label="Aplicar cor atual do texto" title="Aplicar cor atual do texto" (click)="applyCurrentTextColor()"><span class="material-symbols-rounded" aria-hidden="true">text_fields</span><span class="toolbar-color-bar" [style.background]="activeInlineColor()"></span></button>
                  <button type="button" class="toolbar-color-caret" aria-haspopup="menu" [attr.aria-expanded]="textColorMenuOpen()" aria-label="Escolher cor do texto" title="Escolher cor do texto" (click)="toggleToolbarPopup('text', $event)"><span class="material-symbols-rounded" aria-hidden="true">expand_more</span></button>
                  @if (textColorMenuOpen()) {
                    <div class="toolbar-palette-menu review-menu shadow" role="menu" aria-label="Paleta de cor do texto" [style.left.px]="toolbarPopupPosition().left" [style.top.px]="toolbarPopupPosition().top" [style.max-height.px]="toolbarPopupPosition().maxHeight">
                      <span class="toolbar-palette-title">Cores do tema</span>
                      <div class="toolbar-color-swatches">@for (color of toolbarColorPalette; track color) { <button type="button" role="menuitem" [style.background]="color" [attr.aria-label]="'Aplicar cor ' + color" [title]="color" (click)="applyInlineTextColor(color); textColorMenuOpen.set(false)"></button> }</div>
                      <label class="toolbar-custom-color"><span class="material-symbols-rounded" aria-hidden="true">colorize</span> Mais cores<input type="color" [value]="activeInlineColor()" aria-label="Escolher outra cor para o texto" (input)="applyInlineTextColor($any($event.target).value)" (change)="textColorMenuOpen.set(false)" /></label>
                    </div>
                  }
                </div>
                <div class="toolbar-color-split">
                  <button type="button" class="toolbar-color-apply" [class.active]="isHighlightActive()" aria-label="Aplicar marca-texto na seleção" title="Aplicar marca-texto na seleção" (click)="applyCurrentHighlight()"><span class="material-symbols-rounded" aria-hidden="true">ink_highlighter</span><span class="toolbar-color-bar" [style.background]="highlightColor()"></span></button>
                  <button type="button" class="toolbar-color-caret" aria-haspopup="menu" [attr.aria-expanded]="highlightColorMenuOpen()" aria-label="Escolher cor do marca-texto" title="Escolher cor do marca-texto" (click)="toggleToolbarPopup('highlight', $event)"><span class="material-symbols-rounded" aria-hidden="true">expand_more</span></button>
                  @if (highlightColorMenuOpen()) {
                    <div class="toolbar-palette-menu review-menu shadow" role="menu" aria-label="Paleta do marca-texto" [style.left.px]="toolbarPopupPosition().left" [style.top.px]="toolbarPopupPosition().top" [style.max-height.px]="toolbarPopupPosition().maxHeight">
                      <span class="toolbar-palette-title">Cores do marca-texto</span>
                      <div class="toolbar-color-swatches">@for (color of highlightPalette; track color) { <button type="button" role="menuitem" [style.background]="color" [attr.aria-label]="'Aplicar marca-texto ' + color" [title]="color" (click)="setHighlightColor(color); applyHighlightToSelection(); highlightColorMenuOpen.set(false)"></button> }</div>
                      <label class="toolbar-custom-color"><span class="material-symbols-rounded" aria-hidden="true">colorize</span> Mais cores<input type="color" [value]="highlightColor()" aria-label="Escolher outra cor para o marca-texto" (input)="setHighlightColor($any($event.target).value); applyHighlightToSelection()" (change)="highlightColorMenuOpen.set(false)" /></label>
                    </div>
                  }
                </div>
                <div class="toolbar-case-split">
                  <button type="button" class="toolbar-case-button" aria-label="Alternar maiúsculas e minúsculas" title="Alternar maiúsculas e minúsculas (Shift+F3)" (click)="changeTextCaseWithShortcut()"><span class="toolbar-case-glyph" aria-hidden="true"><span>T</span><small>t</small></span></button>
                  <button type="button" class="toolbar-color-caret" [class.active]="caseMenuOpen()" [attr.aria-expanded]="caseMenuOpen()" aria-haspopup="menu" aria-label="Mais opções de maiúsculas e minúsculas" title="Mais opções de maiúsculas e minúsculas" (click)="toggleToolbarPopup('case', $event)"><span class="material-symbols-rounded" aria-hidden="true">expand_more</span></button>
                  @if (caseMenuOpen()) {
                    <div class="toolbar-case-menu toolbar-palette-menu review-menu shadow" role="menu" aria-label="Maiúsculas e minúsculas" [style.left.px]="toolbarPopupPosition().left" [style.top.px]="toolbarPopupPosition().top" [style.max-height.px]="toolbarPopupPosition().maxHeight">
                      <button type="button" role="menuitem" (click)="applyTextCase('uppercase'); caseMenuOpen.set(false)">MAIÚSCULAS</button>
                      <button type="button" role="menuitem" (click)="applyTextCase('lowercase'); caseMenuOpen.set(false)">minúsculas</button>
                      <button type="button" role="menuitem" (click)="applyTextCase('title'); caseMenuOpen.set(false)">Iniciais maiúsculas</button>
                    </div>
                  }
                </div>
                <button type="button" class="clear-inline-format-button" aria-label="Remover formatação de caracteres" title="Remover formatação de caracteres" (click)="runCommand('clearFormatting')"><span class="material-symbols-rounded" aria-hidden="true">format_clear</span></button>
              </div>
              <div class="toolbar-font-row toolbar-inline-row" aria-label="Formatação básica">
                @for (command of inlineCommands; track command.id) {
                  <button type="button" [attr.aria-label]="command.label" [title]="command.label + ' (' + command.shortcut + ')'" [class.active]="isCommandActive(command.id)" (click)="runCommand(command.id)"><span class="material-symbols-rounded" aria-hidden="true">{{ command.icon }}</span></button>
                }
              </div>
              </div>
            </div>
            <span class="toolbar-divider" aria-hidden="true"></span>
            <div id="toolbar-paragraph-group" class="toolbar-group toolbar-paragraph-group" [class.compact-open]="compactToolbarGroup() === 'paragraph'" role="group" aria-label="Estilos e parágrafo">
              <button type="button" class="toolbar-group-toggle" aria-controls="toolbar-paragraph-group" [attr.aria-expanded]="compactToolbarGroup() === 'paragraph'" (click)="toggleCompactToolbarGroup('paragraph', $event)"><span class="material-symbols-rounded" aria-hidden="true">format_paragraph</span><span>Parágrafo</span><span class="material-symbols-rounded" aria-hidden="true">expand_more</span></button>
              <div class="toolbar-group-content" [style.left.px]="compactToolbarGroup() === 'paragraph' ? compactToolbarPosition().left : null" [style.top.px]="compactToolbarGroup() === 'paragraph' ? compactToolbarPosition().top : null" [style.max-width.px]="compactToolbarGroup() === 'paragraph' ? compactToolbarPosition().maxWidth : null" [style.max-height.px]="compactToolbarGroup() === 'paragraph' ? compactToolbarPosition().maxHeight : null">
              <div class="toolbar-paragraph-row">
                <select class="toolbar-select style-select" aria-label="Estilo literário" title="Estilo literário" [value]="activeLiteraryStyle()" (change)="applyLiteraryStyle($any($event.target).value)">
                  <option value="" disabled>Estilo do parágrafo</option>
                  <option value="body">Corpo do texto</option><option value="first-paragraph">Primeiro parágrafo</option><option value="subtitle">Subtítulo</option><option value="heading1">Título 1</option><option value="heading2">Título 2</option><option value="heading3">Título 3</option><option value="epigraph">Epígrafe</option><option value="quote">Citação</option><option value="letter">Carta</option><option value="poem">Poema</option>
                  @if (reusableStyles().length > 0) { <optgroup label="Estilos personalizados">@for (st of reusableStyles(); track st.id) { <option [value]="'custom:' + st.id">{{ st.name }}</option> }</optgroup> }
                </select>
              </div>
              <div class="toolbar-paragraph-row toolbar-structure-row">
                @for (command of structureCommands; track command.id) {
                  <button type="button" [attr.aria-label]="command.label" [title]="command.label + ' (' + command.shortcut + ')'" [class.active]="isCommandActive(command.id)" (click)="runCommand(command.id)"><span class="material-symbols-rounded" aria-hidden="true">{{ command.icon }}</span>@if (command.id === 'heading1') {<small>1</small>} @if (command.id === 'heading2') {<small>2</small>} @if (command.id === 'heading3') {<small>3</small>}</button>
                }
              </div>
              <div class="toolbar-paragraph-row toolbar-paragraph-detail-row">
                @for (command of alignCommands; track command.id) {
                  <button type="button" [attr.aria-label]="command.label" [title]="command.label + ' (' + command.shortcut + ')'" [class.active]="isCommandActive(command.id)" (click)="runCommand(command.id)"><span class="material-symbols-rounded" aria-hidden="true">{{ command.icon }}</span></button>
                }
              </div>
              </div>
            </div>
            <span class="toolbar-divider" aria-hidden="true"></span>
            <div id="toolbar-layout-group" class="toolbar-group toolbar-layout-group" [class.compact-open]="compactToolbarGroup() === 'layout'" role="group" aria-label="Layout e quebras de página">
              <button type="button" class="toolbar-group-toggle" aria-controls="toolbar-layout-group" [attr.aria-expanded]="compactToolbarGroup() === 'layout'" (click)="toggleCompactToolbarGroup('layout', $event)"><span class="material-symbols-rounded" aria-hidden="true">description</span><span>Layout</span><span class="material-symbols-rounded" aria-hidden="true">expand_more</span></button>
              <div class="toolbar-group-content" [style.left.px]="compactToolbarGroup() === 'layout' ? compactToolbarPosition().left : null" [style.top.px]="compactToolbarGroup() === 'layout' ? compactToolbarPosition().top : null" [style.max-width.px]="compactToolbarGroup() === 'layout' ? compactToolbarPosition().maxWidth : null" [style.max-height.px]="compactToolbarGroup() === 'layout' ? compactToolbarPosition().maxHeight : null">
              <div class="toolbar-layout-menu-wrap review-toolbar-group">
              <button type="button" class="toolbar-menu-select" [class.active]="layoutMenuOpen() || pageSettingsModalOpen()" aria-label="Layout" title="Layout, modelos, margens e quebras" (click)="toggleLayoutMenu($event)">Layout <span class="material-symbols-rounded" aria-hidden="true">expand_more</span></button>
              @if (layoutMenuOpen()) {
                <div class="review-menu layout-menu shadow" role="menu" aria-label="Opções de layout" [style.left.px]="layoutMenuPos().left" [style.top.px]="layoutMenuPos().top" [style.max-height.px]="layoutMenuPos().maxHeight">
                  <div class="layout-menu-label">Página e estrutura</div>
                  <button type="button" role="menuitem" (click)="layoutMenuOpen.set(false); openPageSettingsModal('layout')">Configurar página e layout...</button>
                  <button type="button" role="menuitem" (click)="layoutMenuOpen.set(false); openPageSettingsModal('templates')">Modelos editoriais...</button>
                  <button type="button" role="menuitem" (click)="layoutMenuOpen.set(false); openPageSettingsModal('opening')">Abertura de capítulos...</button>
                  <button type="button" role="menuitem" (click)="layoutMenuOpen.set(false); openPageSettingsModal('margins')">Margens e orientação...</button>
                  <button type="button" role="menuitem" (click)="layoutMenuOpen.set(false); openPageSettingsModal('paragraphs')">Parágrafos e estilos...</button>
                  <button type="button" role="menuitem" (click)="layoutMenuOpen.set(false); openPageSettingsModal('headers')">Cabeçalho, rodapé e numeração...</button>
                  <hr />
                  <div class="layout-menu-label">Alinhamento vertical</div>
                  <button type="button" role="menuitem" (click)="layoutMenuOpen.set(false); applyVerticalAlignment('top')">Superior</button>
                  <button type="button" role="menuitem" (click)="layoutMenuOpen.set(false); applyVerticalAlignment('center')">Centralizado</button>
                  <button type="button" role="menuitem" (click)="layoutMenuOpen.set(false); applyVerticalAlignment('bottom')">Inferior</button>
                  <button type="button" role="menuitem" (click)="layoutMenuOpen.set(false); applyVerticalAlignment('justify')">Justificado</button>
                  <hr />
                  <div class="layout-menu-label">Quebras e notas</div>
                  <button type="button" role="menuitem" (click)="layoutMenuOpen.set(false); runCommand('footnote')">Inserir nota de rodapé (Ctrl+Alt+F)</button>
                  <button type="button" role="menuitem" (click)="layoutMenuOpen.set(false); insertEditorialBreak('page')">Quebra de página (Ctrl+Enter)</button>
                  <button type="button" role="menuitem" (click)="layoutMenuOpen.set(false); insertEditorialBreak('next-page')">Quebra de seção — Próxima página</button>
                  <button type="button" role="menuitem" (click)="layoutMenuOpen.set(false); insertEditorialBreak('odd-page')">Quebra de seção — Página ímpar</button>
                  <button type="button" role="menuitem" (click)="layoutMenuOpen.set(false); insertEditorialBreak('even-page')">Quebra de seção — Página par</button>
                  <button type="button" role="menuitem" (click)="layoutMenuOpen.set(false); insertEditorialBreak('continuous')">Quebra de seção — Contínua</button>
                </div>
              }
              </div>
              <div class="toolbar-layout-row toolbar-layout-paragraph-row">
                <select class="toolbar-select toolbar-spacing-select" aria-label="Entrelinha do parágrafo" title="Entrelinha do parágrafo" [value]="activeParagraphLineHeight()" (change)="applyParagraphLineHeight($any($event.target).value)">
                  <option value="" disabled>Entrelinha</option>
                  @for (lh of toolbarLineHeights; track lh) { <option [value]="lh">{{ lh }} ×</option> }
                </select>
                <select class="toolbar-select toolbar-spacing-select" aria-label="Espaço após parágrafo" title="Espaço após o parágrafo (pt)" [value]="activeParagraphGapRem()" (change)="applyParagraphSpacingGap($any($event.target).value)">
                  <option value="" disabled>Espaço após parágrafo</option>
                  @for (gap of toolbarParagraphGaps; track gap) { <option [value]="gap">{{ gap }} pt</option> }
                </select>
              </div>
              <div class="toolbar-layout-row toolbar-layout-actions-row">
                @for (command of layoutParagraphCommands; track command.id) {
                  <button type="button" [attr.aria-label]="command.label" [title]="command.label + ' (' + command.shortcut + ')'" [class.active]="isCommandActive(command.id)" (click)="runCommand(command.id)"><span class="material-symbols-rounded" aria-hidden="true">{{ command.icon }}</span></button>
                }
                <button type="button" [attr.data-testid]="'insert-emdash-btn'" aria-label="Inserir travessão" title="Inserir travessão (Shift+Alt+- / Ctrl+Alt+-)" (click)="runCommand('emdash')"><span class="material-symbols-rounded" aria-hidden="true">remove</span></button>
                <button type="button" aria-label="Inserir quebra de linha" title="Inserir quebra de linha (Shift+Enter)" (click)="runCommand('lineBreak')"><span class="material-symbols-rounded" aria-hidden="true">subdirectory_arrow_right</span></button>
                <button type="button" aria-label="Inserir quebra de página" title="Inserir quebra de página (Ctrl+Enter)" (click)="runCommand('pageBreak')"><span class="material-symbols-rounded" aria-hidden="true">note_add</span></button>
              </div>
              </div>
            </div>
            <span class="toolbar-divider" aria-hidden="true"></span>
            <div id="toolbar-review-group" class="toolbar-group review-toolbar-group" [class.compact-open]="compactToolbarGroup() === 'review'" role="group" aria-label="Diversos e revisão">
              <button type="button" class="toolbar-group-toggle" aria-controls="toolbar-review-group" [attr.aria-expanded]="compactToolbarGroup() === 'review'" (click)="toggleCompactToolbarGroup('review', $event)"><span class="material-symbols-rounded" aria-hidden="true">spellcheck</span><span>Diversos</span><span class="material-symbols-rounded" aria-hidden="true">expand_more</span></button>
              <div class="toolbar-group-content" [style.left.px]="compactToolbarGroup() === 'review' ? compactToolbarPosition().left : null" [style.top.px]="compactToolbarGroup() === 'review' ? compactToolbarPosition().top : null" [style.max-width.px]="compactToolbarGroup() === 'review' ? compactToolbarPosition().maxWidth : null" [style.max-height.px]="compactToolbarGroup() === 'review' ? compactToolbarPosition().maxHeight : null">
              <div class="toolbar-review-row">
                <button type="button" [class.active]="reviewMenuOpen() || contextTab() === 'review'" [attr.aria-expanded]="reviewMenuOpen()" aria-haspopup="menu" aria-label="Revisão ortográfica e gramatical" title="Revisão ortográfica e gramatical (F7)" (click)="toggleReviewMenu()"><span class="material-symbols-rounded" aria-hidden="true">spellcheck</span></button>
                @if (reviewMenuOpen()) {
                  <div class="review-menu shadow" role="menu" aria-label="Opções de revisão">
                    <button type="button" role="menuitem" (click)="reviewMenuOpen.set(false); reviewCurrentChapter()">Revisar capítulo atual (F7)</button>
                    <button type="button" role="menuitem" (click)="reviewMenuOpen.set(false); startFullManuscriptReview()">Revisar manuscrito completo</button>
                    <button type="button" role="menuitem" (click)="toggleAutoReview()">Revisão automática: {{ reviewPrefs().autoReview ? 'Ativada' : 'Desativada' }}</button>
                    <button type="button" role="menuitem" (click)="reviewMenuOpen.set(false); openDictionariesModal()">Gerenciar dicionários</button>
                    <button type="button" role="menuitem" (click)="reviewMenuOpen.set(false); openReviewSettingsModal()">Idioma e regras</button>
                  </div>
                }
              </div>
              <div class="toolbar-review-row">
                <button type="button" aria-label="Mostrar marcas de parágrafo e quebra de linha" title="Mostrar/ocultar marcas de parágrafo e quebra de linha (Ctrl+*)" [class.active]="showFormattingMarks()" (click)="toggleFormattingMarks()"><span class="material-symbols-rounded" aria-hidden="true">format_paragraph</span></button>
                <button type="button" [attr.aria-label]="showBreakMarkers() ? 'Ocultar marcações de quebra de página' : 'Mostrar marcações de quebra de página'" [title]="showBreakMarkers() ? 'Ocultar marcações de quebra de página' : 'Mostrar marcações de quebra de página'" [class.active]="showBreakMarkers()" [attr.aria-pressed]="showBreakMarkers()" (click)="toggleBreakMarkers()"><span class="material-symbols-rounded" aria-hidden="true">draft</span></button>
              </div>
              <div class="toolbar-review-row toolbar-lists-row">
                <button type="button" aria-label="Lista não numerada" title="Lista não numerada (Ctrl+Shift+8)" [class.active]="isCommandActive('bulletList')" (click)="runCommand('bulletList')"><span class="material-symbols-rounded" aria-hidden="true">format_list_bulleted</span></button>
                <div class="toolbar-ordered-list-split">
                  <button type="button" class="toolbar-ordered-list-apply" aria-label="Lista numerada" title="Lista numerada (Ctrl+Shift+7)" [class.active]="isCommandActive('orderedList')" (click)="toggleOrderedListWithOptions()"><span class="material-symbols-rounded" aria-hidden="true">format_list_numbered</span></button>
                  <button type="button" class="toolbar-color-caret" [class.active]="orderedListMenuOpen()" aria-haspopup="menu" [attr.aria-expanded]="orderedListMenuOpen()" aria-label="Opções de lista numerada" title="Opções de lista numerada" (click)="toggleToolbarPopup('orderedList', $event)"><span class="material-symbols-rounded" aria-hidden="true">expand_more</span></button>
                  @if (orderedListMenuOpen()) {
                    <div class="toolbar-ordered-list-menu toolbar-palette-menu review-menu shadow" role="menu" aria-label="Opções de lista numerada" [style.left.px]="toolbarPopupPosition().left" [style.top.px]="toolbarPopupPosition().top" [style.max-height.px]="toolbarPopupPosition().maxHeight">
                      <span class="toolbar-palette-title">Formato da lista</span>
                      <div class="ordered-list-options-grid">
                        <button type="button" role="menuitem" [class.active]="orderedListFormat() === 'decimal'" (click)="applyOrderedListOptions({ listStyleType: 'decimal' })">1, 2, 3</button>
                        <button type="button" role="menuitem" [class.active]="orderedListFormat() === 'lower-alpha'" (click)="applyOrderedListOptions({ listStyleType: 'lower-alpha' })">a, b, c</button>
                        <button type="button" role="menuitem" [class.active]="orderedListFormat() === 'upper-alpha'" (click)="applyOrderedListOptions({ listStyleType: 'upper-alpha' })">A, B, C</button>
                        <button type="button" role="menuitem" [class.active]="orderedListFormat() === 'lower-roman'" (click)="applyOrderedListOptions({ listStyleType: 'lower-roman' })">i, ii, iii</button>
                        <button type="button" role="menuitem" [class.active]="orderedListFormat() === 'upper-roman'" (click)="applyOrderedListOptions({ listStyleType: 'upper-roman' })">I, II, III</button>
                      </div>
                      <span class="toolbar-palette-title">Separador</span>
                      <div class="ordered-list-sep-row">
                        <button type="button" role="menuitem" [class.active]="orderedListSeparator() === '.'" (click)="applyOrderedListOptions({ separator: '.' })">1.</button>
                        <button type="button" role="menuitem" [class.active]="orderedListSeparator() === ')'" (click)="applyOrderedListOptions({ separator: ')' })">1)</button>
                        <button type="button" role="menuitem" [class.active]="orderedListSeparator() === '-'" (click)="applyOrderedListOptions({ separator: '-' })">1-</button>
                      </div>
                      <label class="ordered-list-start-field">
                        <span>Iniciar em</span>
                        <input type="number" min="1" [value]="orderedListStart()" aria-label="Posição inicial da lista" (change)="applyOrderedListOptions({ start: +$any($event.target).value || 1 })" />
                      </label>
                    </div>
                  }
                </div>
              </div>
              </div>
            </div>
          </div>

          <div class="editor-canvas">
            <div
              #paperHost
              class="editor-paper editor-pages"
              [class.show-formatting-marks]="showFormattingMarks()"
              [class.hide-break-markers]="!showBreakMarkers()"
              [style.zoom]="zoomPercent() / 100"
              [style.--bl-book-font]="bookTypography().fontFamily"
              [style.--bl-book-size]="bookTypography().fontSizePt + 'pt'"
              [style.--bl-book-color]="bookTypography().textColor"
              [style.--bl-book-line-height]="bookTypography().lineHeight"
              [style.--bl-book-indent]="bookTypography().firstLineIndentEm + 'em'"
              [style.--bl-book-para-gap]="bookTypography().paragraphSpacingRem + 'rem'"
              [style.--bl-book-align]="bookTypography().defaultTextAlign"
              [style.width]="'min(100%, ' + pageConfig().widthCm + 'cm)'"
              [style.min-height]="'calc(' + pageCount() + ' * ' + pageConfig().heightCm + 'cm + ' + (pageCount() - 1) * 0.6 + 'cm)'"
              [style.padding]="pageConfig().topCm + 'cm ' + pageConfig().outerCm + 'cm ' + pageConfig().bottomCm + 'cm ' + pageConfig().innerCm + 'cm'">
              @if (selectedChapter()) {
                <div class="page-sheets" aria-hidden="true">
                  @for (pg of renderedPages(); track pg.pageNumber) {
                    <div
                      class="page-sheet"
                      [class.page-even]="pg.pageNumber % 2 === 0"
                      [class.page-landscape]="pg.layout.orientation === 'landscape'"
                      [class.page-blank-parity]="pg.isBlankParity"
                      [style.top]="pg.topCss"
                      [style.width]="pg.widthCm + 'cm'"
                      [style.height]="pg.heightCm + 'cm'"
                      [style.padding]="'0 ' + pg.rightCm + 'cm 0 ' + pg.leftCm + 'cm'">
                      @if (pg.layout.headerVisible && !pg.isBlankParity) {
                        <div
                          class="page-sheet-header"
                          [style.height]="pg.topCm + 'cm'"
                          [style.justify-content]="resolveHeaderJustify(pg.logicalNumber)"
                          [style.font-family]="pageConfig().headerFooter.headerFontFamily || 'inherit'"
                          [style.font-size.pt]="pageConfig().headerFooter.headerFontSizePt || 9"
                          [style.color]="pageConfig().headerFooter.headerColor || '#666666'"
                          [style.font-weight]="pageConfig().headerFooter.headerBold ? '700' : '400'"
                          [style.font-style]="pageConfig().headerFooter.headerItalic ? 'italic' : 'normal'"
                          [style.text-decoration]="pageConfig().headerFooter.headerUnderline ? 'underline' : 'none'"
                          [style.text-transform]="pageConfig().headerFooter.headerUppercase ? 'uppercase' : 'none'">
                          <span>{{ resolveHeaderText(pg.logicalNumber, pg.layout, pg.pageNumber) }}</span>
                        </div>
                      }
                      @if ((pg.layout.footerVisible || pg.layout.pageNumberVisible) && !pg.isBlankParity) {
                        <div
                          class="page-sheet-footer"
                          [style.height]="pg.bottomCm + 'cm'"
                          [style.justify-content]="resolveFooterJustify(pg.logicalNumber)"
                          [style.font-family]="pageConfig().headerFooter.footerFontFamily || 'inherit'"
                          [style.font-size.pt]="pageConfig().headerFooter.footerFontSizePt || 9"
                          [style.color]="pageConfig().headerFooter.footerColor || '#666666'"
                          [style.font-weight]="pageConfig().headerFooter.footerBold ? '700' : '400'"
                          [style.font-style]="pageConfig().headerFooter.footerItalic ? 'italic' : 'normal'"
                          [style.text-decoration]="pageConfig().headerFooter.footerUnderline ? 'underline' : 'none'"
                          [style.text-transform]="pageConfig().headerFooter.footerUppercase ? 'uppercase' : 'none'">
                          <span>{{ resolveFooterText(pg.logicalNumber, pg.layout, pg.pageNumber) }}</span>
                        </div>
                      }
                    </div>
                  }
                </div>
              }
              @if (!selectedChapter()) {
                <p class="editor-placeholder">Nenhum capítulo selecionado. Crie um capítulo na árvore à esquerda para começar a escrever.</p>
              }
              <div #editorHost class="tiptap-editor" [class.hidden]="!selectedChapter()"></div>
              @if (selectedChapter() && footnotes().length > 0) {
                <section class="editor-footnotes" aria-label="Notas de rodapé">
                  <hr class="footnotes-rule" />
                  <ol class="footnotes-list">
                    @for (fn of footnotes(); track fn.id) {
                      <li>
                        <button type="button" class="footnote-edit-link" (click)="openFootnoteModal(fn)">
                          <strong>{{ fn.index }}.</strong> {{ fn.text }}
                        </button>
                      </li>
                    }
                  </ol>
                </section>
              }
            </div>
          </div>

          <footer class="editor-status">
            <span>{{ wordCount() }} palavras</span>
            <span>{{ characterCount() }} caracteres</span>
            <span>Página {{ activePageNumber() }} de {{ totalChapterEndPage() }} ({{ pageConfig().widthCm }} × {{ pageConfig().heightCm }} cm)</span>
            <span class="status-template-badge">{{ activePageTemplateName() }}</span>
            <span>Português (Brasil)</span>
            <div class="zoom-control" role="group" aria-label="Zoom da página">
              <button type="button" aria-label="Diminuir zoom" title="Diminuir zoom" [disabled]="zoomPercent() <= 50" (click)="zoomOut()">−</button>
              <button type="button" class="zoom-value" aria-label="Redefinir zoom para 100%" title="Redefinir zoom (100%)" (click)="resetZoom()">{{ zoomPercent() }}%</button>
              <button type="button" aria-label="Aumentar zoom" title="Aumentar zoom" [disabled]="zoomPercent() >= 200" (click)="zoomIn()">+</button>
            </div>
          </footer>
        </section>

        @if (contextPanelOpen()) {
          <aside class="manuscript-context" aria-label="Painel contextual">
            <div class="context-panel-heading">
              <div>
                <p class="eyebrow">CONTEXTO DO CAPÍTULO</p>
                <h3>Informações</h3>
              </div>
              <button class="btn btn-sm btn-outline-secondary icon-btn" type="button" [class.active]="contextPanelExpanded()" [attr.aria-pressed]="contextPanelExpanded()" [attr.aria-label]="contextPanelExpanded() ? 'Restaurar largura do painel contextual' : 'Expandir painel contextual'" [title]="contextPanelExpanded() ? 'Restaurar largura do painel contextual' : 'Expandir painel contextual e ocultar Estrutura'" (click)="toggleContextPanelExpanded()">⇔</button>
            </div>
            <div class="tabs-scroll-row">
              <button type="button" class="tabs-scroll-arrow" aria-label="Rolar abas para a esquerda" (click)="scrollTabs(contextTabsEl, -110)">‹</button>
              <div #contextTabsEl class="context-tabs" role="tablist" (wheel)="onTabsWheel($event)">
                <button type="button" role="tab" [attr.aria-selected]="contextTab() === 'notes'" [class.active]="contextTab() === 'notes'" (click)="contextTab.set('notes'); loadAuthorNotes()">Notas</button>
                <button type="button" role="tab" [attr.aria-selected]="contextTab() === 'review'" [class.active]="contextTab() === 'review'" (click)="contextTab.set('review')">Revisão @if (totalReviewCount() > 0) { ({{ totalReviewCount() }}) }</button>
                <button type="button" role="tab" [attr.aria-selected]="contextTab() === 'refs'" [class.active]="contextTab() === 'refs'" (click)="contextTab.set('refs'); loadAuthorReferences(); loadWorkContent()">Referências</button>
                <button type="button" role="tab" [attr.aria-selected]="contextTab() === 'content'" [class.active]="contextTab() === 'content'" (click)="contextTab.set('content'); loadWorkContent()">Conteúdo</button>
                <button type="button" role="tab" [attr.aria-selected]="contextTab() === 'chapter'" [class.active]="contextTab() === 'chapter'" (click)="contextTab.set('chapter'); loadWorkContent()">Capítulo</button>
                <button type="button" role="tab" [attr.aria-selected]="contextTab() === 'chat'" [class.active]="contextTab() === 'chat'" (click)="contextTab.set('chat')">Conversar</button>
              </div>
              <button type="button" class="tabs-scroll-arrow" aria-label="Rolar abas para a direita" (click)="scrollTabs(contextTabsEl, 110)">›</button>
            </div>
            @if (contextTab() === 'notes') {
              <div class="context-body author-content-panel">
                <div class="author-content-toolbar"><span>Anotações organizadas pela sequência do manuscrito</span><button type="button" class="btn btn-sm btn-primary" [disabled]="!selectedChapter()" (click)="openAuthorContentModal('note')">Incluir nota</button></div>
                @if (authorNotesLoading()) { <p class="context-muted" role="status">Carregando notas...</p> }
                @for (group of notesGroupedByChapter(); track group.sectionId) {
                  <section class="manuscript-content-group">
                    <h4>{{ group.sectionTitle }}</h4>
                    @for (note of group.items; track note.id) {
                      <details class="manuscript-content-item author-content-card">
                        <summary><span>{{ note.title || 'Anotação' }}</span><small>{{ note.updatedAt.slice(0, 10) }}</small></summary>
                        <div class="author-rich-content" [innerHTML]="note.contentHtml"></div>
                        <div class="author-content-actions"><button type="button" (click)="openAuthorContentModal('note', note)">Editar</button><button type="button" (click)="deleteAuthorNote(note)">Excluir</button></div>
                      </details>
                    }
                  </section>
                } @empty {
                  @if (!authorNotesLoading()) { <p class="context-muted">Nenhuma anotação ainda. Selecione um capítulo e inclua uma nota.</p> }
                }
              </div>
            } @else if (contextTab() === 'review') {
              <div class="context-body review-panel" aria-label="Painel de revisão">
                @if (!reviewAvailable()) {
                  <p class="review-warning" role="status">Revisor indisponível no momento. A edição do manuscrito continua liberada.</p>
                }
                @if (fullReviewJob(); as job) {
                  <div class="review-job-box">
                    <div class="review-job-row">
                      <span>Revisão completa: {{ job.processedChapters }}/{{ job.totalChapters }}</span>
                      @if (job.status === 'QUEUED' || job.status === 'RUNNING') {
                        <button class="btn btn-sm btn-outline-secondary" type="button" (click)="cancelFullManuscriptReview()">Cancelar</button>
                      }
                    </div>
                    <small class="context-muted">Status: {{ job.status }}</small>
                  </div>
                }
                <div class="tabs-scroll-row">
                  <button type="button" class="tabs-scroll-arrow" aria-label="Rolar filtros para a esquerda" (click)="scrollTabs(reviewFiltersEl, -110)">‹</button>
                  <div #reviewFiltersEl class="review-filters" (wheel)="onTabsWheel($event)">
                    <button type="button" [class.active]="reviewFilter() === 'all'" (click)="setReviewFilter('all')">Todas ({{ allMatchesForFilter().length }})</button>
                    <button type="button" [class.active]="reviewFilter() === 'spell'" (click)="setReviewFilter('spell')">Ortografia ({{ countByCategory('spell') }})</button>
                    <button type="button" [class.active]="reviewFilter() === 'grammar'" (click)="setReviewFilter('grammar')">Gramática ({{ countByCategory('grammar') }})</button>
                    <button type="button" [class.active]="reviewFilter() === 'style'" (click)="setReviewFilter('style')">Estilo ({{ countByCategory('style') }})</button>
                  </div>
                  <button type="button" class="tabs-scroll-arrow" aria-label="Rolar filtros para a direita" (click)="scrollTabs(reviewFiltersEl, 110)">›</button>
                </div>
                @if (reviewFilter() === 'style') {
                  <div class="review-style-action">
                    <button type="button" class="btn btn-sm btn-outline-primary" [disabled]="styleReviewLoading() || !selectedChapter()" (click)="reviewCurrentChapterStyle()">
                      <span class="material-symbols-rounded" aria-hidden="true">auto_awesome</span>
                      {{ styleReviewLoading() ? 'Analisando estilo…' : 'Análise de Estilo' }}
                    </button>
                    <small>LanguageTool verifica regras objetivas automaticamente; esta análise editorial é executada somente quando solicitada. Nada é alterado sem sua decisão.</small>
                  </div>
                  @if (styleReviewError()) { <p class="review-warning" role="status">{{ styleReviewError() }}</p> }
                  @if (styleReport(); as report) {
                    <section class="style-editorial-report" aria-label="Relatório editorial do capítulo">
                      <h4>Diagnóstico editorial do capítulo</h4>
                      <p class="style-report-disclaimer">Padrões formulaicos não determinam autoria por IA.</p>
                      <div class="style-report-metrics">
                        <span>{{ report.paragraphsAnalyzed }} parágrafo(s)</span>
                        <span>{{ report.paragraphsWithIntervention }} com apontamentos</span>
                        <span>{{ report.paragraphsWithoutIntervention }} sem intervenção</span>
                      </div>
                      <p class="style-report-diagnosis">Parágrafos com intervenção: {{ styleReportInterventionPercent(report) }}%</p>
                      <p class="style-report-diagnosis"><strong>{{ report.state }}</strong> · Intervenção: {{ report.interventionNeed }} · Voz: {{ report.voiceConsistency }}</p>
                      @if (styleReviewModel()) { <p class="style-report-diagnosis">Modelo utilizado: {{ styleReviewModel() }}</p> }
                      @for (item of report.diagnosis; track $index) { <p class="style-report-diagnosis">{{ item }}</p> }
                      <details><summary>Quantitativo editorial</summary>
                        <ul>
                          <li>Prioridade alta / média / baixa: {{ report.counts.high }} / {{ report.counts.medium }} / {{ report.counts.low }}</li>
                          <li>Problemas técnicos / tempo verbal / clareza: {{ report.counts.technical }} / {{ report.counts.tense }} / {{ report.counts.clarity }}</li>
                          <li>Repetições e redundâncias: {{ report.counts.repetitionRedundancy }}</li>
                          <li>Padrões formulaicos: {{ report.counts.formulaicPatterns }}</li>
                          <li>Ritmo e estrutura / diálogos / oportunidades: {{ report.counts.rhythmStructure }} / {{ report.counts.dialogue }} / {{ report.counts.editorialOpportunities }}</li>
                        </ul>
                      </details>
                      @if (report.strengths.length) {
                        <details><summary>Pontos fortes</summary><ul>@for (item of report.strengths; track $index) { <li>{{ item }}</li> }</ul></details>
                      }
                      @if (report.weaknesses.length) {
                        <details><summary>Pontos a revisar</summary><ul>@for (item of report.weaknesses; track $index) { <li>{{ item }}</li> }</ul></details>
                      }
                      @if (stylePatterns().length) {
                        <details><summary>Padrões recorrentes ({{ stylePatterns().length }})</summary>
                          @for (pattern of stylePatterns(); track $index) {
                            <p class="style-pattern-item"><strong>{{ pattern.name }}</strong> · {{ pattern.count }} ocorrência(s) · {{ pattern.intensity }}<br />{{ pattern.paragraphs.length ? 'Parágrafos ' + pattern.paragraphs.join(', ') + '. ' : '' }}{{ pattern.effect }}</p>
                          }
                        </details>
                      }
                      @if (report.preserve.length) {
                        <details><summary>Elementos a preservar</summary><ul>@for (item of report.preserve; track $index) { <li>{{ item }}</li> }</ul></details>
                      }
                    </section>
                  }
                }
                @if (reviewLoading()) {
                  <p class="context-muted" role="status">Analisando texto...</p>
                } @else if (visibleReviewMatches().length === 0) {
                  <p class="context-muted">{{ styleReport() && reviewFilter() === 'style' ? 'A análise terminou: não encontrou pontos que justifiquem intervenção neste capítulo.' : 'Nenhuma ocorrência encontrada.' }}</p>
                } @else {
                  <div class="review-list">
                    @for (m of visibleReviewMatches(); track m.id) {
                      <article class="review-card" [class]="'review-card review-card-' + m.category">
                        <div class="review-card-head">
                          <span class="review-badge">{{ categoryLabel(m.category) }}</span>
                          @if (m.chapterTitle) { <small>{{ m.chapterTitle }}</small> }
                        </div>
                        <button type="button" class="review-word" (click)="focusMatch(m)">{{ m.matchedText || '(trecho)' }}</button>
                        @if (m.paragraph) { <small class="review-paragraph-ref">Parágrafo {{ m.paragraph }} · {{ m.ruleId.startsWith('AI_STYLE:') ? 'análise editorial por IA' : 'LanguageTool' }}</small> }
                        <p class="review-msg">{{ m.message }}</p>
                        @if (m.replacements.length > 0) {
                          <div class="review-suggestions">
                            @for (rep of m.replacements; track rep) {
                              <button type="button" class="review-suggestion-chip" (click)="applySuggestion(m, rep)">{{ rep }}</button>
                            }
                          </div>
                        }
                        <div class="review-actions">
                          <button type="button" (click)="ignoreOccurrence(m)">Ignorar</button>
                          @if (m.matchedText) {
                            <button type="button" (click)="ignoreAllOccurrences(m.matchedText)">Ignorar todas</button>
                            <button type="button" (click)="addTermToPersonal(m.matchedText)">+ Pessoal</button>
                            <button type="button" (click)="addTermToWork(m.matchedText)">+ Obra</button>
                          }
                          <button type="button" (click)="disableRule(m.ruleId)">Desabilitar regra</button>
                        </div>
                      </article>
                    }
                  </div>
                }
              </div>
            } @else if (contextTab() === 'refs') {
              <div class="context-body author-content-panel">
                <div class="author-content-toolbar"><span>Conteúdo de apoio escrito por você</span><button type="button" class="btn btn-sm btn-primary" (click)="openAuthorContentModal('reference')">Incluir</button></div>
                @if (authorReferencesLoading()) { <p class="context-muted" role="status">Carregando referências...</p> }
                @for (category of [{ key: 'CHARACTER', label: 'Personagens' }, { key: 'REAL_PERSON', label: 'Pessoas reais' }, { key: 'PLACE', label: 'Locais' }, { key: 'OBJECT', label: 'Objetos' }, { key: 'ORGANIZATION', label: 'Organizações' }, { key: 'EVENT', label: 'Eventos' }, { key: 'OTHER', label: 'Outros' }]; track category.key) {
                  @if (authorReferencesByType(category.key).length > 0) {
                    <section class="manuscript-content-group">
                      <h4>{{ category.label }} <span>{{ authorReferencesByType(category.key).length }}</span></h4>
                      @for (reference of authorReferencesByType(category.key); track reference.id) {
                        <details class="manuscript-content-item author-content-card">
                          <summary><span>{{ reference.title || referenceTypeLabel(reference.type) }}</span><small>{{ reference.linkedEntityName || 'Sem vínculo' }}</small></summary>
                          <div class="author-rich-content" [innerHTML]="reference.contentHtml"></div>
                          @if (reference.linkedEntityId) {
                            @if (linkedContentEntity(reference.linkedEntityId); as entity) {
                              @if (entity.aliases.length) { <p class="content-aliases">Também chamado: {{ entity.aliases.join(', ') }}</p> }
                              <ul class="content-appearance-list author-linked-appearances">
                                @for (appearance of entity.appearances; track appearance.sectionId) {
                                  <li>
                                    <details class="content-chapter-appearance">
                                      <summary><span>{{ appearance.title }}</span><small>{{ appearance.chunkCount }} trecho(s)</small></summary>
                                      <ul class="content-chunk-list">
                                        @for (chunk of appearance.chunks; track chunk.id) {
                                          <li><button type="button" (click)="jumpToChatSource(appearance.sectionId, chunk.content)">{{ chunk.content }}</button></li>
                                        }
                                      </ul>
                                    </details>
                                  </li>
                                }
                              </ul>
                            } @else {
                              <p class="context-muted">Carregue o Conteúdo da obra para ver os capítulos e trechos relacionados.</p>
                            }
                          }
                          <div class="author-link-controls">
                            <label [for]="'author-reference-link-' + reference.id">Vincular ao conteúdo</label>
                            <select [id]="'author-reference-link-' + reference.id" class="form-control" [value]="referenceLinkTargets()[reference.id] ?? reference.linkedEntityId" (change)="setReferenceLinkTarget(reference.id, $any($event.target).value)" (blur)="linkReferenceToContent(reference, $any($event.target).value)">
                              <option value="">Sem vínculo</option>
                              @for (entity of entitiesForReference(reference.type); track entity.id) { <option [value]="entity.id">{{ entity.name }}</option> }
                            </select>
                          </div>
                          @if (referenceLinkErrors()[reference.id]) { <p class="author-link-error" role="alert">{{ referenceLinkErrors()[reference.id] }}</p> }
                          <div class="author-content-actions"><button type="button" (click)="openAuthorContentModal('reference', reference)">Editar</button><button type="button" (click)="deleteAuthorReference(reference)">Excluir</button></div>
                        </details>
                      }
                    </section>
                  }
                }
                @if (!authorReferencesLoading() && authorReferences().length === 0) { <p class="context-muted">Adicione referências, descrições ou informações sobre a história e vincule-as ao Conteúdo quando desejar.</p> }
              </div>
            } @else if (contextTab() === 'content') {
              <div class="context-body manuscript-content-panel" aria-label="Conteúdo da obra">
                <div class="content-processing-controls" aria-label="Carregamento do conteúdo">
                  @if (contextualizingAll()) {
                    <div class="content-processing-running">
                      <div class="ai-progress-head">
                        <span>{{ contextualizeProgress()?.label || 'Carregando conteúdo...' }}</span>
                        <span>{{ contextualizeProgress()?.current || 0 }}/{{ contextualizeProgress()?.total || 0 }} ({{ contextualizeProgress()?.percent || 0 }}%)</span>
                      </div>
                      <div class="ai-progress-track"><div class="ai-progress-fill" [style.width.%]="contextualizeProgress()?.percent || 0"></div></div>
                    </div>
                    <button type="button" class="btn btn-sm btn-outline-danger" [disabled]="contextualizeCanceling() || !contextualizationJobId()" (click)="cancelContextualization()">
                      {{ contextualizeCanceling() ? 'Interrompendo...' : 'Interromper' }}
                    </button>
                  } @else if ((workContent()?.loadedChapterCount ?? 0) === 0) {
                    <button type="button" class="btn btn-sm btn-primary" [disabled]="contextualizingAll() || workContentLoading()" (click)="contextualizeAllChapters(false)">Carregar</button>
                  } @else {
                    <button type="button" class="btn btn-sm btn-outline-secondary" [disabled]="contextualizingAll() || workContentLoading()" (click)="contextualizeAllChapters(false)">Atualizar</button>
                    <button type="button" class="btn btn-sm btn-outline-secondary" [disabled]="contextualizingAll() || workContentLoading()" (click)="contextualizeAllChapters(true)">Reprocessar</button>
                  }
                </div>
                @if (contextualizeAllMessage()) { <p class="ai-context-summary" role="status">{{ contextualizeAllMessage() }}</p> }
                @if (contextualizeError()) { <p class="modal-error visible" role="alert">{{ contextualizeError() }}</p> }
                @if ((workContent()?.staleChapterCount ?? 0) > 0) {
                  <div class="content-stale-note" role="status">
                    <span>{{ workContent()?.staleChapterCount }} capítulo(s) têm dados antigos; eles ficam ocultos até serem extraídos novamente do manuscrito.</span>
                  </div>
                }
                @if (workContentLoading()) {
                  <p class="context-muted" role="status">Carregando conteúdo da obra...</p>
                } @else if (!workContent()?.entities?.length && !workContent()?.events?.length && !(workContent()?.staleChapterCount ?? 0)) {
                  <p class="context-muted">Ainda não há personagens, locais, objetos ou eventos contextualizados nesta obra.</p>
                } @else if (!workContent()?.entities?.length && !workContent()?.events?.length) {
                  <p class="context-muted">Não há referências atuais para exibir enquanto os capítulos desatualizados não forem reprocessados.</p>
                } @else {
                  @for (category of [{ key: 'PERSONAGEM', label: 'Personagens' }, { key: 'LUGAR', label: 'Locais' }, { key: 'OBJETO', label: 'Objetos' }, { key: 'ORGANIZACAO', label: 'Organizações' }]; track category.key) {
                    @if (contentEntitiesByKind(category.key).length > 0) {
                      <section class="manuscript-content-group">
                        <h4>{{ category.label }} <span>{{ contentEntitiesByKind(category.key).length }}</span></h4>
                        @for (entity of contentEntitiesByKind(category.key); track entity.id) {
                          <details class="manuscript-content-item">
                            <summary><span>{{ entity.name }}</span><small>{{ entity.appearances.length }} capítulo(s)</small></summary>
                            @if (entity.aliases.length) { <p class="content-aliases">Também chamado: {{ entity.aliases.join(', ') }}</p> }
                            <ul class="content-appearance-list">
                              @for (appearance of entity.appearances; track appearance.sectionId) {
                                <li>
                                  <details class="content-chapter-appearance">
                                    <summary><span>{{ appearance.title }}</span><small>{{ appearance.chunkCount }} trecho(s)</small></summary>
                                    <ul class="content-chunk-list">
                                      @for (chunk of appearance.chunks; track chunk.id) {
                                        <li><button type="button" (click)="jumpToChatSource(appearance.sectionId, chunk.content)">{{ chunk.content }}</button></li>
                                      }
                                    </ul>
                                  </details>
                                </li>
                              }
                            </ul>
                          </details>
                        }
                      </section>
                    }
                  }
                  @if (workContent()?.events?.length) {
                    <section class="manuscript-content-group">
                      <h4>Eventos <span>{{ workContent()?.events?.length }}</span></h4>
                      @for (event of workContent()?.events ?? []; track event.id) {
                        <details class="manuscript-content-item">
                          <summary><span>{{ event.title }}</span><small>{{ event.sectionTitle }}</small></summary>
                          <p>{{ event.description }}</p>
                          <button type="button" class="content-appearance-link" (click)="jumpToChatSource(event.sectionId)">Abrir {{ event.sectionTitle }}</button>
                        </details>
                      }
                    </section>
                  }
                }
              </div>
            } @else if (contextTab() === 'chapter') {
              <div class="context-body manuscript-content-panel" aria-label="Conteúdo do capítulo">
                @if (!selectedChapter()) {
                  <p class="context-muted">Selecione um capítulo para ver os dados carregados.</p>
                } @else if (workContentLoading()) {
                  <p class="context-muted" role="status">Carregando dados deste capítulo...</p>
                } @else {
                  @for (category of [{ key: 'PERSONAGEM', label: 'Personagens' }, { key: 'LUGAR', label: 'Locais' }, { key: 'OBJETO', label: 'Objetos' }, { key: 'ORGANIZACAO', label: 'Organizações' }]; track category.key) {
                    @if (chapterContentEntitiesByKind(category.key).length > 0) {
                      <section class="manuscript-content-group">
                        <h4>{{ category.label }} <span>{{ chapterContentEntitiesByKind(category.key).length }}</span></h4>
                        @for (entity of chapterContentEntitiesByKind(category.key); track entity.id) {
                          <details class="manuscript-content-item">
                            <summary><span>{{ entity.name }}</span><small>{{ entity.appearances[0].chunks.length }} trecho(s)</small></summary>
                            @if (entity.aliases.length) { <p class="content-aliases">Também chamado: {{ entity.aliases.join(', ') }}</p> }
                            <ul class="content-chunk-list">
                              @for (chunk of entity.appearances[0].chunks; track chunk.id) {
                                <li><button type="button" (click)="jumpToChatSource(selectedChapter()!.id, chunk.content)">{{ chunk.content }}</button></li>
                              }
                            </ul>
                          </details>
                        }
                      </section>
                    }
                  }
                  @if (chapterContentEvents().length > 0) {
                    <section class="manuscript-content-group">
                      <h4>Eventos <span>{{ chapterContentEvents().length }}</span></h4>
                      @for (event of chapterContentEvents(); track event.id) {
                        <details class="manuscript-content-item">
                          <summary><span>{{ event.title }}</span><small>{{ selectedChapter()?.title }}</small></summary>
                          <p>{{ event.description }}</p>
                          <button type="button" class="content-appearance-link" (click)="jumpToChatSource(event.sectionId)">Abrir este capítulo</button>
                        </details>
                      }
                    </section>
                  }
                  @if (!chapterContentEntitiesByKind('PERSONAGEM').length && !chapterContentEntitiesByKind('LUGAR').length && !chapterContentEntitiesByKind('OBJETO').length && !chapterContentEntitiesByKind('ORGANIZACAO').length && !chapterContentEvents().length) {
                    <p class="context-muted">Este capítulo ainda não tem dados carregados. Use Carregar na aba Conteúdo.</p>
                  }
                }
              </div>
            } @else {
              <div class="context-body ai-chat-body">
                <div class="chat-header-bar">
                  <span class="chat-header-title">Assistente da Obra</span>
                  @if (chatMessages().length > 0) {
                    <button type="button" class="chat-clear-btn" (click)="clearManuscriptChat()">Nova conversa</button>
                  }
                </div>
                <div #chatThread class="chat-thread" aria-label="Conversa sobre o manuscrito">
                  @if (chatMessages().length === 0) {
                    <div class="chat-empty-state">
                      <p class="chat-empty-lead">Converse sobre personagens, eventos, conexões ou cenas da sua história.</p>
                      <div class="chat-suggestions">
                        <button type="button" class="chat-suggestion-chip" (click)="askSuggestion('Quem são os personagens principais?')">Quem são os personagens principais?</button>
                        <button type="button" class="chat-suggestion-chip" (click)="askSuggestion('Quais eventos já ocorreram na história?')">Quais eventos já ocorreram na história?</button>
                        <button type="button" class="chat-suggestion-chip" (click)="askSuggestion('Resuma o que já aconteceu na história.')">Resuma o que já aconteceu na história</button>
                      </div>
                    </div>
                  }
                  @for (msg of chatMessages(); track $index) {
                    <div class="chat-msg" [attr.data-chat-message-index]="$index" [class.user]="msg.role === 'user'" [class.assistant]="msg.role === 'assistant'">
                      @if (msg.role === 'assistant') {
                        <span class="chat-assistant-meta"><span class="chat-ai-dot" aria-hidden="true"></span> Bear Lore IA</span>
                      }
                      <article class="chat-bubble" [class.user]="msg.role === 'user'" [class.assistant]="msg.role === 'assistant'">
                        @if (msg.role === 'assistant') {
                          <div class="chat-markdown" [innerHTML]="formatChatMarkdown(msg.content)"></div>
                        } @else {
                          <p>{{ msg.content }}</p>
                        }
                        @if (msg.sources && msg.sources.length > 0) {
                          <div class="chat-sources">
                            @for (src of msg.sources; track $index) {
                              <button type="button" class="chat-source-chip" [title]="src.excerpt" (click)="jumpToChatSource(src.sectionId, src.excerpt)">
                                {{ src.chapterTitle }} · #{{ src.chunkIndex + 1 }}
                              </button>
                            }
                          </div>
                        }
                      </article>
                    </div>
                  }
                  @if (chatSending()) {
                    <div class="chat-msg assistant">
                      <span class="chat-assistant-meta"><span class="chat-ai-dot" aria-hidden="true"></span> Bear Lore IA</span>
                      <article class="chat-bubble assistant thinking">
                        <p>Pensando...</p>
                      </article>
                    </div>
                  }
                </div>
                @if (chatError()) {
                  <p class="modal-error visible">{{ chatError() }}</p>
                }
                <form class="chat-composer" (submit)="$event.preventDefault(); sendManuscriptChat()">
                  <textarea
                    rows="2"
                    aria-label="Perguntar sobre o manuscrito"
                    placeholder="Pergunte sobre o manuscrito..."
                    [value]="chatDraft()"
                    (input)="chatDraft.set($any($event.target).value)"
                    (keydown)="onChatKeydown($event)"></textarea>
                  <button type="submit" class="chat-send-btn" aria-label="Enviar" title="Enviar (Enter)" [disabled]="chatSending() || !chatDraft().trim()">
                    {{ chatSending() ? '…' : '↑' }}
                  </button>
                </form>
              </div>
            }
          </aside>
          @if (authorContentModal()) {
            <div class="app-modal-backdrop" role="presentation" (click)="closeAuthorContentModal()">
              <section class="app-modal author-content-modal" role="dialog" aria-modal="true" aria-labelledby="author-content-modal-title" (click)="$event.stopPropagation()">
                <button class="modal-close" type="button" aria-label="Fechar" (click)="closeAuthorContentModal()"><span class="material-symbols-rounded" aria-hidden="true">close</span></button>
                <p class="eyebrow">{{ authorContentModal() === 'reference' ? 'REFERÊNCIA DA OBRA' : 'ANOTAÇÃO DO CAPÍTULO' }}</p>
                <h2 id="author-content-modal-title">{{ authorContentEditingId() ? 'Editar' : 'Incluir' }} {{ authorContentModal() === 'reference' ? 'conteúdo' : 'nota' }}</h2>
                @if (authorContentModal() === 'reference') {
                  <label for="author-reference-type">Tipo</label>
                  <select id="author-reference-type" class="form-control" [value]="authorContentType()" (change)="setAuthorContentType($any($event.target).value)">
                    <option value="CHARACTER">Personagem</option><option value="REAL_PERSON">Pessoa real</option><option value="PLACE">Local</option><option value="OBJECT">Objeto</option><option value="ORGANIZATION">Organização</option><option value="EVENT">Evento</option><option value="OTHER">Outro</option>
                  </select>
                }
                <label for="author-content-title">Título (opcional)</label>
                <input id="author-content-title" class="form-control" maxlength="200" [value]="authorContentTitle()" (input)="authorContentTitle.set($any($event.target).value)" />
                <div class="author-editor-toolbar" role="toolbar" aria-label="Formatação do texto">
                  <div class="toolbar-group" role="group" aria-label="Estilo, fonte e cor">
                    <select class="style-select author-style-select" aria-label="Estilo do parágrafo" title="Estilo do parágrafo" (change)="formatAuthorContent('formatBlock', $any($event.target).value)">
                      <option value="p">Corpo do texto</option><option value="h1">Título 1</option><option value="h2">Título 2</option><option value="h3">Título 3</option><option value="blockquote">Citação</option>
                    </select>
                    <select class="toolbar-select toolbar-font-select" aria-label="Fonte" title="Fonte do texto" (change)="formatAuthorContent('fontName', $any($event.target).value)">
                      @for (font of bookFontOptions; track font.value) { <option [value]="font.value">{{ font.label.split(' — ')[0] }}</option> }
                    </select>
                    <select class="toolbar-select toolbar-size-select" aria-label="Tamanho da fonte" title="Tamanho da fonte (pt)" (change)="applyAuthorFontSize($any($event.target).value)">
                      @for (size of authorFontSizes; track size) { <option [value]="size" [selected]="size === 12">{{ size }} pt</option> }
                    </select>
                    <label class="toolbar-color-btn" title="Cor do texto selecionado" aria-label="Cor do texto"><span class="material-symbols-rounded" aria-hidden="true">text_fields</span><span class="toolbar-color-bar" [style.background]="authorTextColor()"></span><input type="color" aria-label="Selecionar cor do texto" [value]="authorTextColor()" (input)="authorTextColor.set($any($event.target).value); formatAuthorContent('foreColor', $any($event.target).value)" /></label>
                  </div>
                  <span class="toolbar-divider" aria-hidden="true"></span>
                  <div class="toolbar-group" role="group" aria-label="Formatação básica">
                    <button type="button" aria-label="Negrito" title="Negrito" (mousedown)="$event.preventDefault()" (click)="formatAuthorContent('bold')"><span class="material-symbols-rounded" aria-hidden="true">format_bold</span></button>
                    <button type="button" aria-label="Itálico" title="Itálico" (mousedown)="$event.preventDefault()" (click)="formatAuthorContent('italic')"><span class="material-symbols-rounded" aria-hidden="true">format_italic</span></button>
                    <button type="button" aria-label="Sublinhado" title="Sublinhado" (mousedown)="$event.preventDefault()" (click)="formatAuthorContent('underline')"><span class="material-symbols-rounded" aria-hidden="true">format_underlined</span></button>
                  </div>
                  <span class="toolbar-divider" aria-hidden="true"></span>
                  <div class="toolbar-group" role="group" aria-label="Alinhamento e listas">
                    <button type="button" aria-label="Alinhar à esquerda" title="Alinhar à esquerda" (mousedown)="$event.preventDefault()" (click)="formatAuthorContent('justifyLeft')"><span class="material-symbols-rounded" aria-hidden="true">format_align_left</span></button>
                    <button type="button" aria-label="Centralizar" title="Centralizar" (mousedown)="$event.preventDefault()" (click)="formatAuthorContent('justifyCenter')"><span class="material-symbols-rounded" aria-hidden="true">format_align_center</span></button>
                    <button type="button" aria-label="Justificar" title="Justificar" (mousedown)="$event.preventDefault()" (click)="formatAuthorContent('justifyFull')"><span class="material-symbols-rounded" aria-hidden="true">format_align_justify</span></button>
                    <button type="button" aria-label="Lista com marcadores" title="Lista com marcadores" (mousedown)="$event.preventDefault()" (click)="formatAuthorContent('insertUnorderedList')"><span class="material-symbols-rounded" aria-hidden="true">format_list_bulleted</span></button>
                    <button type="button" aria-label="Lista numerada" title="Lista numerada" (mousedown)="$event.preventDefault()" (click)="formatAuthorContent('insertOrderedList')"><span class="material-symbols-rounded" aria-hidden="true">format_list_numbered</span></button>
                  </div>
                </div>
                <div #authorContentEditor class="author-content-editor" contenteditable="true" role="textbox" aria-label="Conteúdo formatado" aria-multiline="true" [innerHTML]="authorContentHTML()"></div>
                @if (authorContentError()) { <p class="modal-error visible" role="alert">{{ authorContentError() }}</p> }
                <div class="author-content-modal-actions"><button type="button" class="btn btn-outline-secondary" (click)="closeAuthorContentModal()">Cancelar</button><button type="button" class="btn btn-primary" [disabled]="authorContentSaving()" (click)="saveAuthorContent()">{{ authorContentSaving() ? 'Salvando...' : 'Salvar' }}</button></div>
              </section>
            </div>
          }
        }
      </section>
    }

    @if (mergeCharacterSource(); as source) {
      <div class="app-modal-backdrop" role="presentation" (click)="mergeCharacterSource.set(null)">
        <section class="app-modal" role="dialog" aria-modal="true" aria-labelledby="merge-character-title" (click)="$event.stopPropagation()">
          <button class="modal-close" type="button" aria-label="Fechar" (click)="mergeCharacterSource.set(null)"><span class="material-symbols-rounded" aria-hidden="true">close</span></button>
          <p class="eyebrow">CURADORIA DE IDENTIDADE</p>
          <h2 id="merge-character-title">Unificar personagem</h2>
          <p><strong>{{ source.name }}</strong> será incorporado ao personagem escolhido. Aliases, menções, relações e referências dos chunks serão preservados; a operação pode ser desfeita pela curadoria.</p>
          <label for="merge-character-target">Identidade principal</label>
          <select id="merge-character-target" [value]="mergeCharacterTargetId()" (change)="mergeCharacterTargetId.set($any($event.target).value); mergeCharacterPreview.set(null)">
            <option value="">Selecione um personagem</option>
            @for (candidate of mergeCharacterCandidates(); track candidate.id) {
              <option [value]="candidate.id">{{ candidate.name }}</option>
            }
          </select>
          @if (mergeCharacterPreview(); as preview) {
            <div class="merge-preview-summary" aria-live="polite">
              <p>A prévia encontrou:</p>
              <ul>
                <li>{{ preview.aliasCount }} alias(es)</li>
                <li>{{ preview.mentionCount }} menção(ões)</li>
                <li>{{ preview.chunkReferenceCount }} referências de chunks</li>
                <li>{{ preview.eventParticipantCount }} participações em eventos</li>
                <li>{{ preview.relationshipCount }} relações</li>
                @if (preview.conflicts.length) { <li>{{ preview.conflicts.length }} conflito(s) de fatos para revisão</li> }
              </ul>
            </div>
          }
          @if (mergeCharacterError()) { <p class="modal-error visible" role="alert">{{ mergeCharacterError() }}</p> }
          <div class="modal-actions">
            <button type="button" (click)="mergeCharacterSource.set(null)">Cancelar</button>
            @if (!mergeCharacterPreview()) {
              <button type="button" class="btn btn-primary" [disabled]="mergeCharacterBusy() || !mergeCharacterTargetId()" (click)="previewCharacterMerge()">{{ mergeCharacterBusy() ? 'Analisando…' : 'Ver prévia' }}</button>
            } @else {
              <button type="button" class="btn btn-primary" [disabled]="mergeCharacterBusy()" (click)="confirmCharacterMerge()">{{ mergeCharacterBusy() ? 'Unificando…' : 'Confirmar unificação' }}</button>
            }
          </div>
        </section>
      </div>
    }

    @if (importModalOpen()) {
      <div class="app-modal-backdrop" role="presentation" (click)="closeImportModal()">
        <section class="app-modal import-modal" role="dialog" aria-modal="true" aria-labelledby="import-work-title" (click)="$event.stopPropagation()">
          <button class="modal-close" type="button" aria-label="Fechar" (click)="closeImportModal()"><span class="material-symbols-rounded" aria-hidden="true">close</span></button>
          <p class="eyebrow">IMPORTAÇÃO</p>
          <h2 id="import-work-title">Importar manuscrito</h2>

          @if (!importPreview()) {
            <p>Envie um arquivo <strong>.docx</strong>, <strong>.pdf</strong>, <strong>.md</strong> ou <strong>.txt</strong> para detectar os capítulos e revisar antes de criar a obra.</p>

            <label for="import-file-input">Arquivo do manuscrito</label>
            <div class="import-dropzone">
              <input id="import-file-input" type="file" accept=".docx,.pdf,.txt,.md,text/plain,text/markdown,application/pdf,application/vnd.openxmlformats-officedocument.wordprocessingml.document" (change)="onImportFileSelected($event)" />
            </div>
            <p class="context-muted mt-2">Tamanho máximo: 90 MB para .docx/.pdf e 120 MB para .txt/.md.</p>

            <label for="import-initial-title">Título da obra (opcional)</label>
            <input id="import-initial-title" class="form-control workspace-name-input" [value]="importTitleDraft()" (input)="importTitleDraft.set($any($event.target).value)" placeholder="Se vazio, usa o nome do arquivo" maxlength="200" />

            <p class="modal-error" [class.visible]="importError()">{{ importError() }}</p>
            <div class="modal-actions">
              <button type="button" (click)="closeImportModal()">Cancelar</button>
              <button class="btn btn-primary" type="button" [disabled]="importBusy() || !importSelectedFile()" (click)="analyzeImportFile()">{{ importBusy() ? 'Analisando...' : 'Analisar arquivo' }}</button>
            </div>
          } @else {
            <p>Revise os metadados e a divisão de capítulos antes de confirmar a importação.</p>

            <label for="import-preview-title">Título da obra</label>
            <input id="import-preview-title" class="form-control workspace-name-input" [value]="importTitleDraft()" (input)="importTitleDraft.set($any($event.target).value)" maxlength="200" />

            <label for="import-preview-genre">Gênero</label>
            <input id="import-preview-genre" class="form-control workspace-name-input" [value]="importGenreDraft()" (input)="importGenreDraft.set($any($event.target).value)" placeholder="Ex.: Fantasia, Suspense, Ficção" maxlength="120" />

            <label for="import-preview-authors">Autores (separados por vírgula)</label>
            <input id="import-preview-authors" class="form-control workspace-name-input" [value]="importAuthorsDraft()" (input)="importAuthorsDraft.set($any($event.target).value)" placeholder="Ex.: Maria Silva, João Souza" maxlength="300" />

            <p class="import-summary">{{ importPreview()!.blocks.length }} bloco(s) extraído(s) · {{ importChaptersDraft().length }} capítulo(s)</p>
            <div class="import-chapters-list">
              @for (ch of importChaptersDraft(); track $index; let idx = $index) {
                <div class="import-chapter-row">
                  <div class="import-chapter-head">
                    <input class="form-control workspace-name-input" [attr.aria-label]="'Título do capítulo ' + (idx + 1)" [value]="ch.title" (input)="updateImportChapterTitle(idx, $any($event.target).value)" maxlength="200" />
                    @if (idx > 0) {
                      <button class="btn btn-sm btn-outline-secondary" type="button" (click)="mergeImportChapterWithPrevious(idx)">Mesclar</button>
                    }
                  </div>
                  <div class="import-chapter-meta">
                    <span>Blocos {{ ch.startBlockIndex + 1 }}–{{ ch.endBlockIndex + 1 }}</span>
                    <span>{{ ch.endBlockIndex - ch.startBlockIndex + 1 }} bloco(s)</span>
                  </div>
                  <div class="import-chapter-snippet">{{ importChapterSnippet(ch) }}</div>
                </div>
              }
            </div>

            <p class="modal-error" [class.visible]="importError()">{{ importError() }}</p>
            <div class="modal-actions">
              <button type="button" (click)="resetImportPreview()">Voltar</button>
              <button class="btn btn-primary" type="button" [disabled]="importBusy()" (click)="commitImportPreview()">{{ importBusy() ? 'Importando...' : 'Confirmar importação' }}</button>
            </div>
          }
        </section>
      </div>
    }

    @if (duplicateWorkTarget(); as target) {
      <div class="app-modal-backdrop" role="presentation" (click)="closeDuplicateWorkModal()">
        <section class="app-modal" role="dialog" aria-modal="true" aria-labelledby="duplicate-work-modal-title" (click)="$event.stopPropagation()">
          <button class="modal-close" type="button" aria-label="Fechar" (click)="closeDuplicateWorkModal()"><span class="material-symbols-rounded" aria-hidden="true">close</span></button>
          <p class="eyebrow">CONFIRMAÇÃO</p>
          <h2 id="duplicate-work-modal-title">Duplicar manuscrito</h2>
          <p>Deseja criar uma cópia completa do manuscrito <strong>{{ target.title }}</strong>, incluindo estrutura e capítulos?</p>
          <p class="modal-error" [class.visible]="duplicateWorkError()">{{ duplicateWorkError() }}</p>
          <div class="modal-actions">
            <button type="button" (click)="closeDuplicateWorkModal()">Cancelar</button>
            <button class="btn btn-primary" type="button" [disabled]="duplicatingWork()" (click)="confirmDuplicateWork()">{{ duplicatingWork() ? 'Duplicando...' : 'Duplicar manuscrito' }}</button>
          </div>
        </section>
      </div>
    }

    @if (deleteChapterTarget(); as target) {
      <div class="app-modal-backdrop" role="presentation" (click)="closeDeleteChapterModal()">
        <section class="app-modal" role="dialog" aria-modal="true" aria-labelledby="delete-chapter-modal-title" (click)="$event.stopPropagation()">
          <button class="modal-close" type="button" aria-label="Fechar" (click)="closeDeleteChapterModal()"><span class="material-symbols-rounded" aria-hidden="true">close</span></button>
          <p class="eyebrow">CONFIRMAÇÃO</p>
          <h2 id="delete-chapter-modal-title">Excluir capítulo</h2>
          <p>Tem certeza que deseja excluir o capítulo <strong>{{ target.title }}</strong>?</p>
          <p class="modal-error" [class.visible]="deleteChapterError()">{{ deleteChapterError() }}</p>
          <div class="modal-actions">
            <button type="button" (click)="closeDeleteChapterModal()">Cancelar</button>
            <button class="btn btn-danger" type="button" [disabled]="deletingChapter()" (click)="confirmDeleteChapter()">{{ deletingChapter() ? 'Excluindo...' : 'Excluir capítulo' }}</button>
          </div>
        </section>
      </div>
    }

    @if (removePartTarget(); as partTarget) {
      <div class="app-modal-backdrop" role="presentation" (click)="closeRemovePartModal()">
        <section class="app-modal" role="dialog" aria-modal="true" aria-labelledby="remove-part-modal-title" (click)="$event.stopPropagation()">
          <button class="modal-close" type="button" aria-label="Fechar" (click)="closeRemovePartModal()"><span class="material-symbols-rounded" aria-hidden="true">close</span></button>
          <p class="eyebrow">ESTRUTURA</p>
          <h2 id="remove-part-modal-title">Remover separador de parte</h2>
          <p>Deseja remover o separador <strong>{{ partTarget.title }}</strong>? Os capítulos desta parte serão mantidos como capítulos sem parte, sem perda de conteúdo.</p>
          <p class="modal-error" [class.visible]="removePartError()">{{ removePartError() }}</p>
          <div class="modal-actions">
            <button type="button" (click)="closeRemovePartModal()">Cancelar</button>
            <button class="btn btn-primary" type="button" [disabled]="removingPart()" (click)="confirmRemovePart()">{{ removingPart() ? 'Removendo...' : 'Remover separador' }}</button>
          </div>
        </section>
      </div>
    }

    @if (moveChapterTarget(); as moveTarget) {
      <div class="app-modal-backdrop" role="presentation" (click)="closeMoveChapterModal()">
        <section class="app-modal" role="dialog" aria-modal="true" aria-labelledby="move-chapter-modal-title" (click)="$event.stopPropagation()">
          <button class="modal-close" type="button" aria-label="Fechar" (click)="closeMoveChapterModal()"><span class="material-symbols-rounded" aria-hidden="true">close</span></button>
          <p class="eyebrow">ESTRUTURA</p>
          <h2 id="move-chapter-modal-title">Mover capítulo</h2>
          <p>Escolha o destino para <strong>{{ moveTarget.chapter.title }}</strong>:</p>
          <label for="move-chapter-dest">Parte de destino</label>
          <select id="move-chapter-dest" class="workspace-name-input" [value]="moveChapterDestPartId()" (change)="moveChapterDestPartId.set($any($event.target).value)">
            <option value="">Sem parte (raiz)</option>
            @for (part of outline()?.parts ?? []; track part.id) {
              <option [value]="part.id">{{ part.title }}</option>
            }
          </select>
          <p class="modal-error" [class.visible]="moveChapterError()">{{ moveChapterError() }}</p>
          <div class="modal-actions">
            <button type="button" (click)="closeMoveChapterModal()">Cancelar</button>
            <button class="btn btn-primary" type="button" [disabled]="reorderingSection()" (click)="confirmMoveChapter()">{{ reorderingSection() ? 'Movendo...' : 'Mover capítulo' }}</button>
          </div>
        </section>
      </div>
    }

    @if (deleteWorkTarget(); as target) {
      <div class="app-modal-backdrop" role="presentation" (click)="closeDeleteWorkModal()">
        <section class="app-modal" role="dialog" aria-modal="true" aria-labelledby="delete-work-modal-title" (click)="$event.stopPropagation()">
          <button class="modal-close" type="button" aria-label="Fechar" (click)="closeDeleteWorkModal()"><span class="material-symbols-rounded" aria-hidden="true">close</span></button>
          <p class="eyebrow">CONFIRMAÇÃO</p>
          <h2 id="delete-work-modal-title">Apagar manuscrito</h2>
          <p>Tem certeza que deseja apagar o manuscrito <strong>{{ target.title }}</strong>? Esta ação removerá o manuscrito da listagem.</p>
          <p class="modal-error" [class.visible]="deleteWorkError()">{{ deleteWorkError() }}</p>
          <div class="modal-actions">
            <button type="button" (click)="closeDeleteWorkModal()">Cancelar</button>
            <button class="btn btn-danger" type="button" [disabled]="deletingWork()" (click)="confirmDeleteWork()">{{ deletingWork() ? 'Apagando...' : 'Apagar manuscrito' }}</button>
          </div>
        </section>
      </div>
    }

    @if (createWorkModalOpen()) {
      <div class="app-modal-backdrop" role="presentation" (click)="closeCreateWorkModal()">
        <section class="app-modal" role="dialog" aria-modal="true" aria-labelledby="create-work-title" (click)="$event.stopPropagation()">
          <button class="modal-close" type="button" aria-label="Fechar" (click)="closeCreateWorkModal()"><span class="material-symbols-rounded" aria-hidden="true">close</span></button>
          <p class="eyebrow">NOVO MANUSCRITO</p>
          <h2 id="create-work-title">Criar manuscrito</h2>
          <p>Defina o título, o gênero e os autores da obra.</p>

          <label for="work-title">Nome do manuscrito</label>
          <input id="work-title" class="form-control workspace-name-input" [value]="workTitleDraft()" (input)="workTitleDraft.set($any($event.target).value)" placeholder="Ex.: Crônicas do Norte" maxlength="200" autofocus />

          <label for="work-genre">Gênero</label>
          <input id="work-genre" class="form-control workspace-name-input" [value]="workGenreDraft()" (input)="workGenreDraft.set($any($event.target).value)" placeholder="Ex.: Fantasia, Suspense, Ficção científica" maxlength="120" />

          <div class="authors-header">
            <label>Autores</label>
            <button class="btn btn-sm btn-outline-secondary" type="button" (click)="addAuthorField()">+ Adicionar autor</button>
          </div>
          <div class="authors-list">
            @for (author of workAuthorsDraft(); track $index; let idx = $index) {
              <div class="author-row">
                <input class="form-control workspace-name-input" [attr.aria-label]="'Autor ' + (idx + 1)" [value]="author" (input)="updateAuthorField(idx, $any($event.target).value)" placeholder="Nome do autor" maxlength="120" />
                @if (workAuthorsDraft().length > 1) {
                  <button class="btn btn-sm btn-outline-secondary" type="button" [attr.aria-label]="'Remover autor ' + (idx + 1)" (click)="removeAuthorField(idx)">Remover</button>
                }
              </div>
            }
          </div>

          <p class="modal-error" [class.visible]="createWorkError()">{{ createWorkError() }}</p>
          <div class="modal-actions">
            <button type="button" (click)="closeCreateWorkModal()">Cancelar</button>
            <button class="btn btn-primary" type="button" [disabled]="creatingWork()" (click)="createWork()">{{ creatingWork() ? 'Criando...' : 'Criar manuscrito' }}</button>
          </div>
        </section>
      </div>
    }

    @if (sectionModalOpen()) {
      <div class="app-modal-backdrop" role="presentation" (click)="closeSectionModal()">
        <section class="app-modal" role="dialog" aria-modal="true" aria-labelledby="section-modal-title" (click)="$event.stopPropagation()">
          <button class="modal-close" type="button" aria-label="Fechar" (click)="closeSectionModal()"><span class="material-symbols-rounded" aria-hidden="true">close</span></button>
          <p class="eyebrow">ESTRUTURA DO MANUSCRITO</p>
          <h2 id="section-modal-title">{{ sectionModalLabel() }}</h2>
          <label for="section-title">Título</label>
          <input id="section-title" class="form-control workspace-name-input" [value]="sectionTitleDraft()" (input)="sectionTitleDraft.set($any($event.target).value)" placeholder="Informe o título" maxlength="200" autofocus />
          <p class="modal-error" [class.visible]="sectionModalError()">{{ sectionModalError() }}</p>
          <div class="modal-actions">
            <button type="button" (click)="closeSectionModal()">Cancelar</button>
            <button class="btn btn-primary" type="button" (click)="createSection()">Criar</button>
          </div>
        </section>
      </div>
    }

    @if (shortcutsOpen()) {
      <div class="app-modal-backdrop" role="presentation" (click)="shortcutsOpen.set(false)">
        <section class="app-modal shortcuts-modal" role="dialog" aria-modal="true" aria-labelledby="shortcuts-title" (click)="$event.stopPropagation()">
          <button class="modal-close" type="button" aria-label="Fechar" (click)="shortcutsOpen.set(false)"><span class="material-symbols-rounded" aria-hidden="true">close</span></button>
          <p class="eyebrow">EDITOR</p>
          <h2 id="shortcuts-title">Atalhos de teclado</h2>
          <p>Referência: Microsoft Word em português do Brasil. Os comandos só atuam dentro do editor.</p>
          <div class="shortcut-list">
            @for (command of editorCommands; track command.id) {
              <div><span>{{ command.label }}</span><kbd>{{ command.shortcut }}</kbd></div>
            }
          </div>
        </section>
      </div>
    }

    @if (footnoteModalOpen()) {
      <div class="app-modal-backdrop" role="presentation" (click)="closeFootnoteModal()">
        <section class="app-modal" role="dialog" aria-modal="true" aria-labelledby="footnote-modal-title" (click)="$event.stopPropagation()">
          <button class="modal-close" type="button" aria-label="Fechar" (click)="closeFootnoteModal()"><span class="material-symbols-rounded" aria-hidden="true">close</span></button>
          <p class="eyebrow">MANUSCRITO</p>
          <h2 id="footnote-modal-title">{{ editingFootnoteId() ? 'Editar nota de rodapé' : 'Inserir nota de rodapé' }}</h2>
          <label for="footnote-text">Texto da nota de rodapé</label>
          <textarea id="footnote-text" class="form-control workspace-name-input" rows="3" [value]="footnoteDraft()" (input)="footnoteDraft.set($any($event.target).value)" placeholder="Digite a nota de rodapé que aparecerá no texto" autofocus></textarea>
          <p class="modal-error" [class.visible]="footnoteError()">{{ footnoteError() }}</p>
          <div class="modal-actions">
            @if (editingFootnoteId()) {
              <button type="button" (click)="removeFootnote()">Remover nota</button>
            }
            <button type="button" (click)="closeFootnoteModal()">Cancelar</button>
            <button class="btn btn-primary" type="button" (click)="saveFootnote()">{{ editingFootnoteId() ? 'Salvar nota' : 'Inserir nota' }}</button>
          </div>
        </section>
      </div>
    }

    @if (exportModalOpen()) {
      <div class="app-modal-backdrop" role="presentation" (click)="exportModalOpen.set(false)">
        <section class="app-modal export-modal" role="dialog" aria-modal="true" aria-labelledby="export-modal-title" (click)="$event.stopPropagation()">
          <button class="modal-close" type="button" aria-label="Fechar" (click)="exportModalOpen.set(false)"><span class="material-symbols-rounded" aria-hidden="true">close</span></button>
          <p class="eyebrow">EXPORTAÇÃO</p>
          <h2 id="export-modal-title">Exportar manuscrito</h2>
          <p>Escolha o formato desejado para baixar a obra.</p>
          <div class="export-format-list" role="radiogroup" aria-label="Formato de exportação">
            <label class="export-format-option" [class.selected]="exportFormatDraft() === 'docx'">
              <input type="radio" name="exportFormat" value="docx" [checked]="exportFormatDraft() === 'docx'" (change)="exportFormatDraft.set('docx')" />
              <div>
                <strong>Word (.docx)</strong>
                <small>Preserva seções, margens, orientação, alinhamento vertical e quebras.</small>
              </div>
            </label>
            <label class="export-format-option" [class.selected]="exportFormatDraft() === 'pdf'">
              <input type="radio" name="exportFormat" value="pdf" [checked]="exportFormatDraft() === 'pdf'" (change)="exportFormatDraft.set('pdf')" />
              <div>
                <strong>PDF (.pdf)</strong>
                <small>Reproduz dimensões, margens, numeração e paginação editorial.</small>
              </div>
            </label>
            <label class="export-format-option" [class.selected]="exportFormatDraft() === 'epub'">
              <input type="radio" name="exportFormat" value="epub" [checked]="exportFormatDraft() === 'epub'" (change)="exportFormatDraft.set('epub')" />
              <div>
                <strong>EPUB (.epub)</strong>
                <small>Formato padrão para leitores digitais.</small>
              </div>
            </label>
            <label class="export-format-option" [class.selected]="exportFormatDraft() === 'markdown'">
              <input type="radio" name="exportFormat" value="markdown" [checked]="exportFormatDraft() === 'markdown'" (change)="exportFormatDraft.set('markdown')" />
              <div>
                <strong>Markdown (.md)</strong>
                <small>Texto estruturado limpo sem marcações visuais.</small>
              </div>
            </label>
          </div>
          <div class="export-scope-section">
            <p class="export-scope-label">Capítulos para exportar</p>
            <div class="export-scope-modes" role="radiogroup" aria-label="Capítulos para exportar">
              <label class="export-scope-pill" [class.selected]="exportScopeMode() === 'all'">
                <input type="radio" name="exportScope" value="all" [checked]="exportScopeMode() === 'all'" (change)="exportScopeMode.set('all')" />
                <span>Obra completa ({{ orderedChapters().length }})</span>
              </label>
              <label class="export-scope-pill" [class.selected]="exportScopeMode() === 'range'">
                <input type="radio" name="exportScope" value="range" [checked]="exportScopeMode() === 'range'" (change)="exportScopeMode.set('range')" />
                <span>Intervalo</span>
              </label>
              <label class="export-scope-pill" [class.selected]="exportScopeMode() === 'custom'">
                <input type="radio" name="exportScope" value="custom" [checked]="exportScopeMode() === 'custom'" (change)="exportScopeMode.set('custom')" />
                <span>Selecionar capítulos</span>
              </label>
            </div>
            @if (exportScopeMode() === 'range') {
              <div class="export-range-row">
                <label>
                  <span>De</span>
                  <select class="form-control workspace-name-input" aria-label="Capítulo inicial" [value]="exportRangeFrom()" (change)="exportRangeFrom.set(+$any($event.target).value)">
                    @for (item of orderedChapters(); track item.chapter.id; let idx = $index) {
                      <option [value]="idx + 1">{{ idx + 1 }}. {{ item.chapter.title }}</option>
                    }
                  </select>
                </label>
                <label>
                  <span>Até</span>
                  <select class="form-control workspace-name-input" aria-label="Capítulo final" [value]="exportRangeTo()" (change)="exportRangeTo.set(+$any($event.target).value)">
                    @for (item of orderedChapters(); track item.chapter.id; let idx = $index) {
                      <option [value]="idx + 1">{{ idx + 1 }}. {{ item.chapter.title }}</option>
                    }
                  </select>
                </label>
              </div>
            }
            @if (exportScopeMode() === 'custom') {
              <div class="export-custom-header">
                <small>{{ exportSelectedIds().length }} de {{ orderedChapters().length }} selecionado(s)</small>
                <div>
                  <button type="button" class="btn btn-sm btn-link" (click)="selectAllExportChapters(true)">Marcar todos</button>
                  <button type="button" class="btn btn-sm btn-link" (click)="selectAllExportChapters(false)">Limpar</button>
                </div>
              </div>
              <div class="export-chapter-checklist" role="group" aria-label="Lista de capítulos">
                @for (item of orderedChapters(); track item.chapter.id; let idx = $index) {
                  <label class="export-chapter-item">
                    <input type="checkbox" [checked]="exportSelectedIds().includes(item.chapter.id)" (change)="toggleExportChapter(item.chapter.id)" />
                    <span>{{ idx + 1 }}. {{ item.chapter.title }}</span>
                  </label>
                }
              </div>
            }
          </div>
          <div class="modal-actions">
            <button type="button" (click)="exportModalOpen.set(false)">Cancelar</button>
            <button class="btn btn-primary" type="button" [disabled]="exporting() || orderedChapters().length === 0 || (exportScopeMode() === 'custom' && exportSelectedIds().length === 0)" (click)="confirmExport()">{{ exporting() ? 'Exportando...' : 'Exportar' }}</button>
          </div>
        </section>
      </div>
    }

    @if (pageSettingsModalOpen()) {
      <div class="app-modal-backdrop" role="presentation" (click)="pageSettingsModalOpen.set(false)">
        <section class="app-modal page-settings-modal" role="dialog" aria-modal="true" aria-labelledby="page-settings-title" (click)="$event.stopPropagation()">
          <button class="modal-close" type="button" aria-label="Fechar" (click)="pageSettingsModalOpen.set(false)"><span class="material-symbols-rounded" aria-hidden="true">close</span></button>
          <p class="eyebrow">DIAGRAMAÇÃO EDITORIAL</p>
          <h2 id="page-settings-title">Página, margens e cabeçalho</h2>

          <div class="context-tabs" role="tablist">
            <button type="button" role="tab" [attr.aria-selected]="pageSettingsTab() === 'layout'" [class.active]="pageSettingsTab() === 'layout'" (click)="pageSettingsTab.set('layout')">Layout</button>
            <button type="button" role="tab" [attr.aria-selected]="pageSettingsTab() === 'margins'" [class.active]="pageSettingsTab() === 'margins'" (click)="pageSettingsTab.set('margins')">Página e Margens</button>
            <button type="button" role="tab" [attr.aria-selected]="pageSettingsTab() === 'paragraphs'" [class.active]="pageSettingsTab() === 'paragraphs'" (click)="pageSettingsTab.set('paragraphs')">Parágrafos</button>
            <button type="button" role="tab" [attr.aria-selected]="pageSettingsTab() === 'headers'" [class.active]="pageSettingsTab() === 'headers'" (click)="pageSettingsTab.set('headers')">Cabeçalho e Rodapé</button>
            <button type="button" role="tab" [attr.aria-selected]="pageSettingsTab() === 'templates'" [class.active]="pageSettingsTab() === 'templates'" (click)="pageSettingsTab.set('templates')">Modelos</button>
            <button type="button" role="tab" [attr.aria-selected]="pageSettingsTab() === 'opening'" [class.active]="pageSettingsTab() === 'opening'" (click)="pageSettingsTab.set('opening')">Abertura</button>
          </div>

          @if (pageSettingsTab() === 'layout') {
            <div class="layout-modal-split">
              <div class="layout-modal-fields">
                <label for="layout-scope">Escopo de aplicação</label>
                <select id="layout-scope" class="form-control workspace-name-input" [value]="layoutScope()" (change)="layoutScope.set($any($event.target).value)">
                  <option value="current-page">Página atual</option>
                  <option value="current-section">Seção atual</option>
                  <option value="current-chapter">Capítulo atual</option>
                  <option value="all-chapters">Todos os capítulos</option>
                  <option value="manuscript">Manuscrito completo</option>
                </select>

                <label for="layout-valign">Alinhamento vertical</label>
                <select id="layout-valign" class="form-control workspace-name-input" [value]="layoutDraft().verticalAlignment" (change)="updateLayoutDraftField('verticalAlignment', $any($event.target).value)">
                  <option value="top">Superior</option>
                  <option value="center">Centralizado</option>
                  <option value="bottom">Inferior</option>
                  <option value="justify">Justificado</option>
                </select>

                <label for="layout-orientation">Orientação da página</label>
                <select id="layout-orientation" class="form-control workspace-name-input" [value]="layoutDraft().orientation" (change)="updateLayoutDraftField('orientation', $any($event.target).value)">
                  <option value="portrait">Retrato</option>
                  <option value="landscape">Paisagem</option>
                </select>

                <label for="layout-template-quick">Aplicar modelo editorial</label>
                <select id="layout-template-quick" class="form-control workspace-name-input" [value]="selectedTemplateIdDraft()" (change)="selectTemplateIntoDraft($any($event.target).value)">
                  <option value="">Personalizado</option>
                  @for (tpl of editorialTemplates(); track tpl.id) {
                    <option [value]="tpl.id">{{ tpl.name }}</option>
                  }
                </select>
              </div>
              <div class="layout-preview-wrap" aria-label="Pré-visualização do layout">
                <span class="layout-preview-caption">Pré-visualização</span>
                <div class="layout-preview-page" [class.landscape]="layoutDraft().orientation === 'landscape'" [class]="'layout-preview-page valign-' + layoutDraft().verticalAlignment + (layoutDraft().orientation === 'landscape' ? ' landscape' : '')">
                  @if (layoutDraft().headerVisible) { <div class="lp-hf">Cabeçalho</div> }
                  <div class="lp-body">
                    <div class="lp-line"></div>
                    <div class="lp-line short"></div>
                    <div class="lp-line"></div>
                  </div>
                  @if (layoutDraft().footerVisible || layoutDraft().pageNumberVisible) { <div class="lp-hf">{{ layoutDraft().pageNumberVisible ? '1' : 'Rodapé' }}</div> }
                </div>
              </div>
            </div>
          } @else if (pageSettingsTab() === 'margins') {
            <label for="page-preset">Formato da página</label>
            <select id="page-preset" class="form-control workspace-name-input" [value]="pageDraft().id" (change)="selectPagePreset($any($event.target).value)">
              @for (preset of pagePresets; track preset.id) {
                <option [value]="preset.id">{{ preset.label }}</option>
              }
              <option value="custom">Personalizado</option>
            </select>

            <div class="page-grid">
              <div>
                <label for="page-width">Largura (cm)</label>
                <input id="page-width" type="number" step="0.1" min="8" max="40" class="form-control workspace-name-input" [value]="pageDraft().widthCm" (input)="updateCustomPageField('widthCm', $any($event.target).value)" />
              </div>
              <div>
                <label for="page-height">Altura (cm)</label>
                <input id="page-height" type="number" step="0.1" min="10" max="50" class="form-control workspace-name-input" [value]="pageDraft().heightCm" (input)="updateCustomPageField('heightCm', $any($event.target).value)" />
              </div>
              <div>
                <label for="margin-top">Superior (cm)</label>
                <input id="margin-top" type="number" step="0.1" min="0.5" max="8" class="form-control workspace-name-input" [value]="pageDraft().topCm" (input)="updateCustomPageField('topCm', $any($event.target).value)" />
              </div>
              <div>
                <label for="margin-bottom">Inferior (cm)</label>
                <input id="margin-bottom" type="number" step="0.1" min="0.5" max="8" class="form-control workspace-name-input" [value]="pageDraft().bottomCm" (input)="updateCustomPageField('bottomCm', $any($event.target).value)" />
              </div>
              <div>
                <label for="margin-inner">{{ pageDraft().mirrored ? 'Interna / Lombada (cm)' : 'Esquerda (cm)' }}</label>
                <input id="margin-inner" type="number" step="0.1" min="0.5" max="8" class="form-control workspace-name-input" [value]="pageDraft().innerCm" (input)="updateCustomPageField('innerCm', $any($event.target).value)" />
              </div>
              <div>
                <label for="margin-outer">{{ pageDraft().mirrored ? 'Externa / Corte (cm)' : 'Direita (cm)' }}</label>
                <input id="margin-outer" type="number" step="0.1" min="0.5" max="8" class="form-control workspace-name-input" [value]="pageDraft().outerCm" (input)="updateCustomPageField('outerCm', $any($event.target).value)" />
              </div>
            </div>

            <label class="mirrored-toggle">
              <input type="checkbox" [checked]="pageDraft().mirrored" (change)="updateCustomMirrored($any($event.target).checked)" />
              <span>Margens espelhadas (lombada interna maior que o corte externo)</span>
            </label>
          } @else if (pageSettingsTab() === 'paragraphs') {
            <div class="dict-add-row" style="margin-top:0;margin-bottom:.75rem;justify-content:space-between;align-items:center">
              <small class="context-muted">Padrão de gráfica: Georgia 11,5 pt, entrelinha 1,5, recuo 1,5 em, justificado.</small>
              <button type="button" class="btn btn-sm btn-outline-secondary" (click)="resetBookTypographyToPrintDefault()">Padrão de livro</button>
            </div>
            <div class="page-grid">
              <div class="page-grid-full">
                <label for="typo-font">Fonte</label>
                <select id="typo-font" class="form-control workspace-name-input" [value]="typographyDraft().fontFamily" (change)="updateTypographyDraft('fontFamily', $any($event.target).value)">
                  @for (f of bookFontOptions; track f.value) {
                    <option [value]="f.value" [title]="f.note">{{ f.label }}</option>
                  }
                </select>
              </div>
              <div>
                <label for="typo-size">Tamanho (pt)</label>
                <input id="typo-size" type="number" step="0.5" min="8" max="36" class="form-control workspace-name-input" [value]="typographyDraft().fontSizePt" (input)="updateTypographyDraft('fontSizePt', +$any($event.target).value || 11.5)" />
              </div>
              <div>
                <label for="typo-color">Cor do texto</label>
                <div class="color-picker-row">
                  <input id="typo-color" type="color" class="color-picker-input" [value]="typographyDraft().textColor" (input)="updateTypographyDraft('textColor', $any($event.target).value)" />
                  <span>{{ typographyDraft().textColor }}</span>
                </div>
              </div>
              <div>
                <label for="typo-align">Alinhamento padrão</label>
                <select id="typo-align" class="form-control workspace-name-input" [value]="typographyDraft().defaultTextAlign" (change)="updateTypographyDraft('defaultTextAlign', $any($event.target).value)">
                  <option value="justify">Justificado</option>
                  <option value="left">Esquerda</option>
                  <option value="center">Centralizado</option>
                  <option value="right">Direita</option>
                </select>
              </div>
              <div>
                <label for="typo-lh">Entrelinha</label>
                <input id="typo-lh" type="number" step="0.05" min="1" max="2.5" class="form-control workspace-name-input" [value]="typographyDraft().lineHeight" (input)="updateTypographyDraft('lineHeight', +$any($event.target).value || 1.5)" />
              </div>
              <div>
                <label for="typo-indent">Recuo 1ª linha (em)</label>
                <input id="typo-indent" type="number" step="0.25" min="0" max="4" class="form-control workspace-name-input" [value]="typographyDraft().firstLineIndentEm" (input)="updateTypographyDraft('firstLineIndentEm', +$any($event.target).value)" />
              </div>
              <div>
                <label for="typo-gap">Espaço entre parágrafos (pt)</label>
                <input id="typo-gap" type="number" step="1" min="0" max="48" class="form-control workspace-name-input" [value]="+(typographyDraft().paragraphSpacingRem * 12).toFixed(0)" (input)="updateTypographyDraft('paragraphSpacingRem', (+$any($event.target).value || 0) / 12)" />
              </div>
            </div>

            <hr />
            <label for="new-style-name">Criar estilo reutilizável</label>
            <div class="dict-add-row">
              <input id="new-style-name" type="text" class="form-control workspace-name-input" placeholder="Ex.: Diálogo, Pensamento, Carta..." [value]="newStyleName()" (input)="newStyleName.set($any($event.target).value)" maxlength="80" />
              <button type="button" class="btn btn-sm btn-primary" (click)="createReusableStyle()">Criar estilo</button>
            </div>
            @if (reusableStyles().length > 0) {
              <div class="dict-list">
                @for (st of reusableStyles(); track st.id) {
                  <div class="dict-item template-item">
                    <div>
                      <strong>{{ st.name }}</strong>
                      <small class="d-block text-muted">{{ st.fontSizePt }} pt · {{ st.textColor }}</small>
                    </div>
                    <div class="template-actions">
                      <button type="button" class="btn btn-sm btn-outline-secondary" (click)="applyReusableStyle(st); pageSettingsModalOpen.set(false)">Aplicar</button>
                      <button type="button" class="btn btn-sm btn-outline-secondary" (click)="deleteReusableStyle(st.id)">Excluir</button>
                    </div>
                  </div>
                }
              </div>
            }
          } @else if (pageSettingsTab() === 'headers') {
            <div class="page-grid">
              <label class="mirrored-toggle">
                <input type="checkbox" [checked]="layoutDraft().headerVisible" (change)="updateLayoutDraftField('headerVisible', $any($event.target).checked)" />
                <span>Exibir cabeçalho nesta seção</span>
              </label>
              <label class="mirrored-toggle">
                <input type="checkbox" [checked]="layoutDraft().footerVisible" (change)="updateLayoutDraftField('footerVisible', $any($event.target).checked)" />
                <span>Exibir rodapé nesta seção</span>
              </label>
              <label class="mirrored-toggle">
                <input type="checkbox" [checked]="layoutDraft().pageNumberVisible" (change)="updateLayoutDraftField('pageNumberVisible', $any($event.target).checked)" />
                <span>Exibir numeração nesta seção</span>
              </label>
              <label class="mirrored-toggle">
                <input type="checkbox" [checked]="layoutDraft().restartPageNumbering" (change)="updateLayoutDraftField('restartPageNumbering', $any($event.target).checked)" />
                <span>Reiniciar numeração na seção</span>
              </label>
            </div>
            @if (layoutDraft().restartPageNumbering) {
              <label for="restart-page-num">Iniciar numeração em</label>
              <input id="restart-page-num" type="number" min="1" max="9999" class="form-control workspace-name-input" [value]="layoutDraft().startPageNumber || 1" (input)="updateLayoutDraftField('startPageNumber', +$any($event.target).value || 1)" />
            }
            <label class="mirrored-toggle">
              <input type="checkbox" [checked]="pageDraft().headerFooter.differentFirstPage" (change)="updateHeaderFooterField('differentFirstPage', $any($event.target).checked)" />
              <span>1ª página diferente</span>
            </label>
            <label class="mirrored-toggle">
              <input type="checkbox" [checked]="pageDraft().headerFooter.differentOddEven" (change)="updateHeaderFooterField('differentOddEven', $any($event.target).checked)" />
              <span>Páginas esquerda e direita diferentes (pares / ímpares)</span>
            </label>

            <div class="hf-editor-shell">
              <div class="hf-toolbar-box">
                <div class="hf-toolbar-head">
                  <div class="hf-target-tabs" role="tablist" aria-label="Área em edição">
                    <button type="button" role="tab" [attr.aria-selected]="hfPreviewTarget() === 'header'" [class.active]="hfPreviewTarget() === 'header'" (click)="hfPreviewTarget.set('header')">Cabeçalho</button>
                    <button type="button" role="tab" [attr.aria-selected]="hfPreviewTarget() === 'footer'" [class.active]="hfPreviewTarget() === 'footer'" (click)="hfPreviewTarget.set('footer')">Rodapé</button>
                  </div>
                  <div class="header-align-group" role="group" aria-label="Posicionamento">
                    <button type="button" [class.active]="activeHfAlign() === 'left'" (click)="setActiveHfAlign('left')">À esquerda</button>
                    <button type="button" [class.active]="activeHfAlign() === 'center'" (click)="setActiveHfAlign('center')">Centralizado</button>
                    <button type="button" [class.active]="activeHfAlign() === 'right'" (click)="setActiveHfAlign('right')">À direita</button>
                    <button type="button" [class.active]="activeHfAlign() === 'mirrored'" (click)="setActiveHfAlign('mirrored')">Espelhado</button>
                  </div>
                </div>

                <div class="header-format-bar">
                  <select class="form-control workspace-name-input" aria-label="Fonte" [value]="activeHfFontFamily()" (change)="setActiveHfField('FontFamily', $any($event.target).value)">
                    <option value="">Mesma do manuscrito</option>
                    @for (opt of bookFontOptions; track opt.value) {
                      <option [value]="opt.value">{{ opt.label }}</option>
                    }
                  </select>
                  <select class="form-control workspace-name-input header-size-select" aria-label="Tamanho (pt)" [value]="'' + activeHfFontSizePt()" (change)="setActiveHfField('FontSizePt', +$any($event.target).value || 9)">
                    <option value="8">8 pt</option>
                    <option value="8.5">8,5 pt</option>
                    <option value="9">9 pt</option>
                    <option value="9.5">9,5 pt</option>
                    <option value="10">10 pt</option>
                    <option value="11">11 pt</option>
                    <option value="12">12 pt</option>
                  </select>
                  <input type="color" class="header-color-input" aria-label="Cor" title="Cor" [value]="activeHfColor()" (input)="setActiveHfField('Color', $any($event.target).value)" />
                  <div class="header-style-toggles" role="group" aria-label="Estilos">
                    <button type="button" aria-label="Negrito" title="Negrito" [class.active]="activeHfBool('Bold')" (click)="setActiveHfField('Bold', !activeHfBool('Bold'))"><strong>B</strong></button>
                    <button type="button" aria-label="Itálico" title="Itálico" [class.active]="activeHfBool('Italic')" (click)="setActiveHfField('Italic', !activeHfBool('Italic'))"><em>I</em></button>
                    <button type="button" aria-label="Sublinhado" title="Sublinhado" [class.active]="activeHfBool('Underline')" (click)="setActiveHfField('Underline', !activeHfBool('Underline'))"><u>U</u></button>
                    <button type="button" aria-label="Caixa alta" title="Caixa alta" [class.active]="activeHfBool('Uppercase')" (click)="setActiveHfField('Uppercase', !activeHfBool('Uppercase'))">AA</button>
                  </div>
                </div>

                <div class="hf-var-bar" role="toolbar" aria-label="Inserir variável">
                  <span class="hf-var-target">Variáveis ({{ hfPreviewTarget() === 'header' ? 'Cabeçalho' : 'Rodapé' }}):</span>
                  <button type="button" class="hf-var-chip" (click)="insertHfVariable('{obra}')">+ Obra</button>
                  <button type="button" class="hf-var-chip" (click)="insertHfVariable('{autor}')">+ Autor</button>
                  <button type="button" class="hf-var-chip" (click)="insertHfVariable('{capitulo}')">+ Capítulo</button>
                  <button type="button" class="hf-var-chip" (click)="insertHfVariable('{pagina}')">+ Página</button>
                </div>
              </div>

              <div class="hf-page-tabs" role="tablist" aria-label="Página da pré-visualização">
                @if (pageDraft().headerFooter.differentFirstPage) {
                  <button type="button" role="tab" [attr.aria-selected]="hfPreviewPage() === 'first'" [class.active]="hfPreviewPage() === 'first'" (click)="hfPreviewPage.set('first')">1ª Página</button>
                }
                @if (pageDraft().headerFooter.differentOddEven) {
                  <button type="button" role="tab" [attr.aria-selected]="hfPreviewPage() === 'even'" [class.active]="hfPreviewPage() === 'even'" (click)="hfPreviewPage.set('even')">Página Par</button>
                  <button type="button" role="tab" [attr.aria-selected]="hfPreviewPage() === 'odd'" [class.active]="hfPreviewPage() === 'odd'" (click)="hfPreviewPage.set('odd')">Página Ímpar</button>
                } @else {
                  <button type="button" role="tab" [attr.aria-selected]="hfPreviewPage() === 'odd'" [class.active]="hfPreviewPage() === 'odd'" (click)="hfPreviewPage.set('odd')">Páginas</button>
                }
              </div>

              <div class="hf-preview-card" aria-label="Pré-visualização de cabeçalho e rodapé">
                <div class="hf-preview-zone" [class.active]="hfPreviewTarget() === 'header'" (click)="hfPreviewTarget.set('header')">
                  <input
                    type="text"
                    class="hf-preview-input"
                    aria-label="Modelo do cabeçalho na pré-visualização"
                    placeholder="Clique para digitar ou insira variáveis ({obra}, {capitulo}...)"
                    [value]="headerTemplateValue()"
                    [style.text-align]="resolvePreviewTextAlign(pageDraft().headerFooter.headerAlign || 'center', previewPageNum())"
                    [style.font-family]="pageDraft().headerFooter.headerFontFamily || bookTypography().fontFamily"
                    [style.font-size.pt]="pageDraft().headerFooter.headerFontSizePt || 9"
                    [style.color]="pageDraft().headerFooter.headerColor || '#666666'"
                    [style.font-weight]="pageDraft().headerFooter.headerBold ? '700' : '400'"
                    [style.font-style]="pageDraft().headerFooter.headerItalic ? 'italic' : 'normal'"
                    [style.text-decoration]="pageDraft().headerFooter.headerUnderline ? 'underline' : 'none'"
                    [style.text-transform]="pageDraft().headerFooter.headerUppercase ? 'uppercase' : 'none'"
                    (focus)="hfPreviewTarget.set('header')"
                    (input)="setHeaderTemplate($any($event.target).value)" />
                  <div
                    class="hf-preview-resolved"
                    [style.justify-content]="resolvePreviewJustify(pageDraft().headerFooter.headerAlign || 'center', previewPageNum())"
                    [style.font-family]="pageDraft().headerFooter.headerFontFamily || bookTypography().fontFamily"
                    [style.font-size.pt]="pageDraft().headerFooter.headerFontSizePt || 9"
                    [style.color]="pageDraft().headerFooter.headerColor || '#666666'"
                    [style.font-weight]="pageDraft().headerFooter.headerBold ? '700' : '400'"
                    [style.font-style]="pageDraft().headerFooter.headerItalic ? 'italic' : 'normal'"
                    [style.text-decoration]="pageDraft().headerFooter.headerUnderline ? 'underline' : 'none'"
                    [style.text-transform]="pageDraft().headerFooter.headerUppercase ? 'uppercase' : 'none'">
                    <span>{{ resolveDraftHeaderPreviewText() || '(cabeçalho vazio)' }}</span>
                  </div>
                </div>
                <div class="hf-preview-body" aria-hidden="true">
                  <span></span><span></span><span></span>
                </div>
                <div class="hf-preview-zone hf-preview-zone-footer" [class.active]="hfPreviewTarget() === 'footer'" (click)="hfPreviewTarget.set('footer')">
                  <input
                    type="text"
                    class="hf-preview-input"
                    aria-label="Modelo do rodapé na pré-visualização"
                    placeholder="Clique para digitar ou insira variáveis ({pagina}, {autor}...)"
                    [value]="footerTemplateValue()"
                    [style.text-align]="resolvePreviewTextAlign(pageDraft().headerFooter.footerAlign || 'center', previewPageNum())"
                    [style.font-family]="pageDraft().headerFooter.footerFontFamily || bookTypography().fontFamily"
                    [style.font-size.pt]="pageDraft().headerFooter.footerFontSizePt || 9"
                    [style.color]="pageDraft().headerFooter.footerColor || '#666666'"
                    [style.font-weight]="pageDraft().headerFooter.footerBold ? '700' : '400'"
                    [style.font-style]="pageDraft().headerFooter.footerItalic ? 'italic' : 'normal'"
                    [style.text-decoration]="pageDraft().headerFooter.footerUnderline ? 'underline' : 'none'"
                    [style.text-transform]="pageDraft().headerFooter.footerUppercase ? 'uppercase' : 'none'"
                    (focus)="hfPreviewTarget.set('footer')"
                    (input)="setFooterTemplate($any($event.target).value)" />
                  <div
                    class="hf-preview-resolved"
                    [style.justify-content]="resolvePreviewJustify(pageDraft().headerFooter.footerAlign || 'center', previewPageNum())"
                    [style.font-family]="pageDraft().headerFooter.footerFontFamily || bookTypography().fontFamily"
                    [style.font-size.pt]="pageDraft().headerFooter.footerFontSizePt || 9"
                    [style.color]="pageDraft().headerFooter.footerColor || '#666666'"
                    [style.font-weight]="pageDraft().headerFooter.footerBold ? '700' : '400'"
                    [style.font-style]="pageDraft().headerFooter.footerItalic ? 'italic' : 'normal'"
                    [style.text-decoration]="pageDraft().headerFooter.footerUnderline ? 'underline' : 'none'"
                    [style.text-transform]="pageDraft().headerFooter.footerUppercase ? 'uppercase' : 'none'">
                    <span>{{ resolveDraftFooterPreviewText() || '(rodapé vazio)' }}</span>
                  </div>
                </div>
              </div>
            </div>

            <div class="page-grid">
              <div>
                <label for="hf-pos">Numeração da página</label>
                <select id="hf-pos" class="form-control workspace-name-input" [value]="pageDraft().headerFooter.pageNumberPosition" (change)="updateHeaderFooterField('pageNumberPosition', $any($event.target).value)">
                  <option value="footer">Rodapé</option>
                  <option value="header">Cabeçalho</option>
                  <option value="none">Não exibir</option>
                </select>
              </div>
              <div>
                <label class="mirrored-toggle" style="margin-top:2rem!important">
                  <input type="checkbox" [checked]="pageDraft().headerFooter.showPageNumberOnFirstPage" (change)="updateHeaderFooterField('showPageNumberOnFirstPage', $any($event.target).checked)" />
                  <span>Numerar 1ª página</span>
                </label>
              </div>
              <div>
                <label for="hf-prefix">Prefixo da página</label>
                <input id="hf-prefix" class="form-control workspace-name-input" [value]="pageDraft().headerFooter.pageNumberPrefix" (input)="updateHeaderFooterField('pageNumberPrefix', $any($event.target).value)" placeholder="Ex.: Pág. " maxlength="20" />
              </div>
              <div>
                <label for="hf-suffix">Sufixo da página</label>
                <input id="hf-suffix" class="form-control workspace-name-input" [value]="pageDraft().headerFooter.pageNumberSuffix" (input)="updateHeaderFooterField('pageNumberSuffix', $any($event.target).value)" placeholder="Ex.:  -" maxlength="20" />
              </div>
            </div>
          } @else if (pageSettingsTab() === 'templates') {
            <div class="dict-add-row">
              <input type="text" class="form-control workspace-name-input" aria-label="Nome do novo modelo" placeholder="Salvar configuração atual como modelo..." [value]="customTemplateName()" (input)="customTemplateName.set($any($event.target).value)" maxlength="120" />
              <button type="button" class="btn btn-sm btn-primary" (click)="saveCurrentAsTemplate()">Salvar modelo</button>
            </div>
            <div class="dict-list">
              @for (tpl of editorialTemplates(); track tpl.id) {
                <div class="dict-item template-item">
                  <div>
                    <strong>{{ tpl.name }}</strong>
                    <small class="d-block text-muted">{{ tpl.isSystem ? 'Predefinido' : 'Personalizado' }} · {{ verticalAlignmentLabel(tpl.layout.verticalAlignment) }} · {{ tpl.layout.pageNumberVisible ? 'Numerada' : 'Sem número' }}</small>
                  </div>
                  <div class="template-actions">
                    <button type="button" class="btn btn-sm btn-outline-secondary" (click)="applyTemplateDirectly(tpl)">Aplicar</button>
                    <button type="button" class="btn btn-sm btn-outline-secondary" (click)="duplicateTemplate(tpl)">Duplicar</button>
                    @if (!tpl.isSystem) {
                      <button type="button" class="btn btn-sm btn-outline-secondary" (click)="deleteCustomTemplate(tpl.id)">Excluir</button>
                    }
                  </div>
                </div>
              }
            </div>
          } @else if (pageSettingsTab() === 'opening') {
            <label for="opening-mode">Apresentação do título do capítulo</label>
            <select id="opening-mode" class="form-control workspace-name-input" [value]="openingDraft().mode" (change)="updateOpeningDraftField('mode', $any($event.target).value)">
              <option value="same-page">Título e narrativa na mesma página</option>
              <option value="title-page">Página exclusiva para o título</option>
              <option value="no-title">Sem título visível</option>
            </select>
            <div class="page-grid" style="margin-top:.75rem">
              <label class="mirrored-toggle">
                <input type="checkbox" [checked]="openingDraft().showNumber" (change)="updateOpeningDraftField('showNumber', $any($event.target).checked)" />
                <span>Exibir número do capítulo</span>
              </label>
              <label class="mirrored-toggle">
                <input type="checkbox" [checked]="openingDraft().showTitle" (change)="updateOpeningDraftField('showTitle', $any($event.target).checked)" />
                <span>Exibir nome do capítulo</span>
              </label>
              <label class="mirrored-toggle">
                <input type="checkbox" [checked]="openingDraft().showOrnament" (change)="updateOpeningDraftField('showOrnament', $any($event.target).checked)" />
                <span>Exibir ornamento</span>
              </label>
              <label class="mirrored-toggle">
                <input type="checkbox" [checked]="openingDraft().startOnOddPage" (change)="updateOpeningDraftField('startOnOddPage', $any($event.target).checked)" />
                <span>Iniciar em página ímpar</span>
              </label>
            </div>
            <label class="mirrored-toggle">
              <input type="checkbox" [checked]="applyOpeningAsWorkDefault()" (change)="applyOpeningAsWorkDefault.set($any($event.target).checked)" />
              <span>Definir como padrão de abertura de todos os capítulos da obra</span>
            </label>
          }

          <p class="modal-error" [class.visible]="layoutError()">{{ layoutError() }}</p>
          <div class="modal-actions">
            <button type="button" (click)="pageSettingsModalOpen.set(false)">Cancelar</button>
            <button class="btn btn-primary" type="button" (click)="applyPageSettings()">Aplicar</button>
          </div>
        </section>
      </div>
    }

    @if (reviewContextMenu(); as cm) {
      <div class="review-context-backdrop" role="presentation" (click)="reviewContextMenu.set(null)">
        <section class="review-context-menu shadow" role="menu" aria-label="Menu de correção" [style.left.px]="cm.x" [style.top.px]="cm.y" (click)="$event.stopPropagation()">
          <p class="review-context-desc">{{ cm.match.message }}</p>
          @if (cm.match.replacements.length > 0) {
            <div class="review-context-reps">
              @for (rep of cm.match.replacements; track rep) {
                <button type="button" role="menuitem" class="review-suggestion-chip" (click)="applySuggestion(cm.match, rep); reviewContextMenu.set(null)">{{ rep }}</button>
              }
            </div>
          }
          <hr />
          <button type="button" role="menuitem" (click)="ignoreOccurrence(cm.match); reviewContextMenu.set(null)">Ignorar ocorrência</button>
          @if (cm.match.matchedText) {
            <button type="button" role="menuitem" (click)="ignoreAllOccurrences(cm.match.matchedText); reviewContextMenu.set(null)">Ignorar todas</button>
            <button type="button" role="menuitem" (click)="addTermToPersonal(cm.match.matchedText); reviewContextMenu.set(null)">Adicionar ao dicionário pessoal</button>
            <button type="button" role="menuitem" (click)="addTermToWork(cm.match.matchedText); reviewContextMenu.set(null)">Adicionar ao dicionário da obra</button>
          }
          <button type="button" role="menuitem" (click)="disableRule(cm.match.ruleId); reviewContextMenu.set(null)">Desabilitar regra</button>
        </section>
      </div>
    }

    @if (dictionariesModalOpen()) {
      <div class="app-modal-backdrop" role="presentation" (click)="dictionariesModalOpen.set(false)">
        <section class="app-modal page-settings-modal" role="dialog" aria-modal="true" aria-labelledby="dict-modal-title" (click)="$event.stopPropagation()">
          <button class="modal-close" type="button" aria-label="Fechar" (click)="dictionariesModalOpen.set(false)"><span class="material-symbols-rounded" aria-hidden="true">close</span></button>
          <p class="eyebrow">REVISÃO ORTOGRÁFICA</p>
          <h2 id="dict-modal-title">Dicionários personalizados</h2>
          <div class="context-tabs" role="tablist">
            <button type="button" role="tab" [attr.aria-selected]="dictTab() === 'personal'" [class.active]="dictTab() === 'personal'" (click)="dictTab.set('personal')">Pessoal</button>
            <button type="button" role="tab" [attr.aria-selected]="dictTab() === 'work'" [class.active]="dictTab() === 'work'" (click)="dictTab.set('work')">Da obra</button>
          </div>
          <div class="dict-add-row">
            <input class="form-control workspace-name-input" aria-label="Nova palavra no dicionário" [value]="dictNewTerm()" (input)="dictNewTerm.set($any($event.target).value)" placeholder="Adicionar termo" maxlength="120" />
            <button class="btn btn-sm btn-primary" type="button" (click)="addDictionaryTermFromModal()">Adicionar</button>
          </div>
          <input class="form-control workspace-name-input mt-2" aria-label="Pesquisar nos dicionários" [value]="dictSearch()" (input)="dictSearch.set($any($event.target).value)" placeholder="Pesquisar palavra..." />
          <div class="dict-list">
            @for (item of filteredDictionaryTerms(); track item.id) {
              <div class="dict-item">
                <span>{{ item.term }}</span>
                <button class="btn btn-sm btn-outline-secondary" type="button" (click)="removeDictionaryTerm(item)">Remover</button>
              </div>
            } @empty {
              <p class="context-muted">Nenhuma palavra cadastrada.</p>
            }
          </div>
        </section>
      </div>
    }

    @if (reviewSettingsModalOpen()) {
      <div class="app-modal-backdrop" role="presentation" (click)="reviewSettingsModalOpen.set(false)">
        <section class="app-modal" role="dialog" aria-modal="true" aria-labelledby="review-settings-title" (click)="$event.stopPropagation()">
          <button class="modal-close" type="button" aria-label="Fechar" (click)="reviewSettingsModalOpen.set(false)"><span class="material-symbols-rounded" aria-hidden="true">close</span></button>
          <p class="eyebrow">REVISÃO ORTOGRÁFICA E GRAMATICAL</p>
          <h2 id="review-settings-title">Idioma e regras</h2>
          <label for="review-lang">Idioma da revisão</label>
          <select id="review-lang" class="form-control workspace-name-input" [value]="reviewPrefs().language" (change)="changeReviewLanguage($any($event.target).value)">
            <option value="pt-BR">Português (Brasil) — pt-BR</option>
            <option value="en-US">English (US) — en-US</option>
            <option value="es">Español — es</option>
          </select>
          <label class="mirrored-toggle">
            <input type="checkbox" [checked]="reviewPrefs().autoReview" (change)="toggleAutoReview()" />
            <span>Revisão automática durante a escrita</span>
          </label>
          <h3 class="mt-3" style="font-size:.95rem">Regras desabilitadas</h3>
          <div class="dict-list">
            @for (ruleId of reviewPrefs().disabledRules; track ruleId) {
              <div class="dict-item">
                <span>{{ ruleId }}</span>
                <button class="btn btn-sm btn-outline-secondary" type="button" (click)="enableRule(ruleId)">Reabilitar</button>
              </div>
            } @empty {
              <p class="context-muted">Nenhuma regra desabilitada.</p>
            }
          </div>
        </section>
      </div>
    }
  `,
})
export class ManuscriptsPageComponent {
  private readonly http = inject(HttpClient);
  private readonly route = inject(ActivatedRoute);
  private readonly router = inject(Router);
  private readonly destroyRef = inject(DestroyRef);
  private readonly reviewService = inject(ReviewService);
  private readonly layoutService = inject(LayoutService);
  protected readonly state = inject(AppStateService);

  protected readonly editorHost = viewChild<ElementRef<HTMLElement>>('editorHost');
  protected readonly editorToolbar = viewChild<ElementRef<HTMLDivElement>>('editorToolbar');
  protected readonly paperHost = viewChild<ElementRef<HTMLElement>>('paperHost');
  protected readonly authorContentEditor = viewChild<ElementRef<HTMLDivElement>>('authorContentEditor');
  protected readonly chatThread = viewChild<ElementRef<HTMLDivElement>>('chatThread');

  protected readonly workId = signal<string | null>(null);
  protected readonly works = signal<Work[]>([]);
  protected readonly worksLoading = signal(false);
  protected readonly worksError = signal('');

  protected readonly createWorkModalOpen = signal(false);
  protected readonly workTitleDraft = signal('');
  protected readonly workGenreDraft = signal('');
  protected readonly workAuthorsDraft = signal<string[]>(['']);
  protected readonly createWorkError = signal('');
  protected readonly creatingWork = signal(false);
  protected readonly duplicateWorkTarget = signal<Work | null>(null);
  protected readonly duplicatingWork = signal(false);
  protected readonly duplicateWorkError = signal('');
  protected readonly deleteWorkTarget = signal<Work | null>(null);
  protected readonly deletingWork = signal(false);
  protected readonly deleteWorkError = signal('');
  protected readonly deleteChapterTarget = signal<SectionNode | null>(null);
  protected readonly deletingChapter = signal(false);
  protected readonly deleteChapterError = signal('');
  protected readonly removePartTarget = signal<SectionNode | null>(null);
  protected readonly removingPart = signal(false);
  protected readonly removePartError = signal('');
  protected readonly moveChapterTarget = signal<{ chapter: SectionNode; currentPartId: string | null } | null>(null);
  protected readonly moveChapterDestPartId = signal('');
  protected readonly moveChapterError = signal('');
  protected readonly reorderingSection = signal(false);

  protected readonly importModalOpen = signal(false);
  protected readonly importSelectedFile = signal<File | null>(null);
  protected readonly importTitleDraft = signal('');
  protected readonly importGenreDraft = signal('Ficção');
  protected readonly importAuthorsDraft = signal('');
  protected readonly importPreview = signal<ImportPreviewResponse | null>(null);
  protected readonly importChaptersDraft = signal<ImportChapterPlan[]>([]);
  protected readonly importBusy = signal(false);
  protected readonly importError = signal('');

  protected readonly activeWork = signal<Work | null>(null);
  protected readonly manuscriptId = signal<string | null>(null);
  protected readonly outline = signal<ManuscriptOutline | null>(null);
  protected readonly outlineLoading = signal(false);
  protected readonly outlineError = signal('');

  protected readonly collapsedIds = signal<Set<string>>(new Set());
  protected readonly selectedPartId = signal<string | null>(null);
  protected readonly selectedChapter = signal<SectionNode | null>(null);
  protected readonly selectedPartName = signal<string | null>(null);

  protected readonly sectionModalOpen = signal(false);
  protected readonly sectionModalType = signal<'PART' | 'CHAPTER'>('PART');
  protected readonly sectionParentId = signal<string | null>(null);
  protected readonly sectionTitleDraft = signal('');
  protected readonly sectionModalError = signal('');

  protected readonly treePanelOpen = signal(true);
  protected readonly contextPanelOpen = signal(true);
  protected readonly contextPanelExpanded = signal(false);
  protected readonly contextTab = signal<'notes' | 'review' | 'refs' | 'content' | 'chapter' | 'chat'>('notes');
  protected readonly workContentLoading = signal(false);
  protected readonly workContent = signal<{
    entities: Array<{ id: string; name: string; kind: string; aliases: string[]; appearances: Array<{ sectionId: string; title: string; chunkCount: number; chunks: Array<{ id: string; chunkIndex: number; chunkType: string; content: string; surfaceText: string; sourceOffset: number }> }> }>;
    events: Array<{ id: string; title: string; category: string; description: string; certainty: string; approvalStatus: string; sectionId: string; sectionTitle: string }>;
    loadedChapterCount: number;
    staleChapterCount: number;
  } | null>(null);
  private workContentWorkId = '';
  private pendingSourceExcerpt: { sectionId: string; text: string; sourceOffset?: number } | null = null;
  protected readonly chapterContext = signal<{
    status: 'NOT_CONTEXTUALIZED' | 'READY' | 'STALE';
    summary?: string;
    chunkCount: number;
    chunkTypes: Record<string, number>;
    entityCount: number;
    eventCount: number;
    relationCount: number;
    entities: Array<{ entityId?: string; name: string; kind: string; mentions: number; aliases?: string[] }>;
    events: Array<{ eventType?: string; action: string; summary: string; participants: string[]; participantEntityIds?: string[]; certainty: string }>;
    relations: Array<{ source: string; target: string; kind: string; evidence: string }>;
  } | null>(null);
  protected readonly mergeCharacterSource = signal<{ id: string; name: string } | null>(null);
  protected readonly mergeCharacterTargetId = signal('');
  protected readonly mergeCharacterCandidates = signal<Array<{ id: string; name: string }>>([]);
  protected readonly mergeCharacterPreview = signal<{ aliasCount: number; mentionCount: number; chunkReferenceCount: number; eventParticipantCount: number; relationshipCount: number; conflicts: unknown[] } | null>(null);
  protected readonly mergeCharacterBusy = signal(false);
  protected readonly mergeCharacterError = signal('');
  protected readonly mergeCharacterSuccess = signal('');
  protected readonly mergeCharacterMergeId = signal('');
  protected readonly contextualizingAll = signal(false);
  protected readonly contextualizeAllMessage = signal('');
  protected readonly contextualizeProgress = signal<{ current: number; total: number; label: string; percent: number } | null>(null);
  protected readonly contextualizeError = signal('');
  protected readonly contextualizationJobId = signal<string | null>(null);
  protected readonly contextualizeCanceling = signal(false);
  protected readonly contextualizeCancelRequested = signal(false);
  protected readonly chatMessages = signal<Array<{
    role: 'user' | 'assistant';
    content: string;
    sources?: Array<{ sectionId: string; chapterTitle: string; chunkIndex: number; source: string; excerpt: string }>;
  }>>([]);
  protected readonly chatDraft = signal('');
  protected readonly chatSending = signal(false);
  protected readonly chatError = signal('');
  protected readonly chapterNotes = signal('');
  protected readonly authorReferences = signal<AuthorReferenceItem[]>([]);
  protected readonly authorReferencesLoading = signal(false);
  protected readonly authorNotes = signal<AuthorChapterNote[]>([]);
  protected readonly authorNotesLoading = signal(false);
  protected readonly authorContentModal = signal<'reference' | 'note' | null>(null);
  protected readonly authorContentEditingId = signal<string | null>(null);
  protected readonly authorContentType = signal<AuthorReferenceType>('CHARACTER');
  protected readonly authorContentLinkedEntityId = signal('');
  protected readonly authorTextColor = signal('#25243a');
  protected readonly authorFontSizes = [9, 10, 11, 12, 14, 16, 18, 24, 36];
  protected readonly authorContentTitle = signal('');
  protected readonly authorContentHTML = signal('');
  protected readonly authorContentSaving = signal(false);
  protected readonly authorContentError = signal('');
  protected readonly referenceLinkTargets = signal<Record<string, string | undefined>>({});
  protected readonly referenceLinkErrors = signal<Record<string, string>>({});
  private authorReferencesRequest = 0;
  private authorNotesRequest = 0;

  protected readonly reviewMenuOpen = signal(false);
  protected readonly caseMenuOpen = signal(false);
  protected readonly textColorMenuOpen = signal(false);
  protected readonly highlightColorMenuOpen = signal(false);
  protected readonly orderedListMenuOpen = signal(false);
  protected readonly orderedListFormat = signal<'decimal' | 'lower-alpha' | 'upper-alpha' | 'lower-roman' | 'upper-roman'>('decimal');
  protected readonly orderedListSeparator = signal<'.' | ')' | '-'>('.');
  protected readonly orderedListStart = signal(1);
  protected readonly pasteMenuOpen = signal(false);
  protected readonly compactToolbarGroup = signal<string | null>(null);
  protected readonly compactToolbarOverride = signal<'compact' | 'expanded' | null>(null);
  protected readonly autoCompactToolbar = signal(false);
  protected readonly compactToolbarMode = computed(() => {
    const override = this.compactToolbarOverride();
    return override ? override === 'compact' : this.autoCompactToolbar();
  });
  protected readonly compactToolbarPosition = signal({ left: 8, top: 120, maxWidth: 520, maxHeight: 480 });
  protected readonly toolbarColorPalette = ['#000000', '#434343', '#666666', '#999999', '#b7b7b7', '#d9d9d9', '#f3f3f3', '#ffffff', '#c00000', '#ff0000', '#ffc000', '#ffff00', '#92d050', '#00b050', '#00b0f0', '#0070c0', '#002060', '#7030a0'];
  protected readonly highlightPalette = ['#fff2cc', '#ffe699', '#ffd966', '#fff176', '#d9ead3', '#b6d7a8', '#cfe2f3', '#9fc5e8', '#d9d2e9', '#b4a7d6', '#f4cccc', '#ea9999'];
  protected readonly toolbarPopupPosition = signal({ left: 8, top: 120, maxHeight: 260 });
  protected readonly reviewAvailable = signal(true);
  protected readonly reviewLoading = signal(false);
  protected readonly styleReviewLoading = signal(false);
  protected readonly styleReviewError = signal('');
  protected readonly styleReport = signal<StyleEditorialReport | null>(null);
  protected readonly styleReviewModel = signal('');
  protected readonly stylePatterns = signal<StyleReviewPattern[]>([]);
  protected readonly reviewFilter = signal<'all' | ReviewCategory>('all');
  protected readonly chapterMatches = signal<ReviewMatch[]>([]);
  protected readonly fullReviewJob = signal<ManuscriptReviewJob | null>(null);
  protected readonly ignoredOccurrences = signal<Set<string>>(new Set());
  protected readonly ignoredWords = signal<Set<string>>(new Set());
  protected readonly reviewPrefs = signal<ReviewPreferences>({ language: 'pt-BR', autoReview: true, disabledRules: [] });
  protected readonly reviewContextMenu = signal<{ x: number; y: number; match: ReviewMatch } | null>(null);
  protected readonly dictionariesModalOpen = signal(false);
  protected readonly dictTab = signal<'personal' | 'work'>('personal');
  protected readonly dictNewTerm = signal('');
  protected readonly dictSearch = signal('');
  protected readonly personalTerms = signal<DictionaryTerm[]>([]);
  protected readonly workTerms = signal<DictionaryTerm[]>([]);
  protected readonly reviewSettingsModalOpen = signal(false);

  protected readonly allMatchesForFilter = computed(() => {
    const job = this.fullReviewJob();
    const jobMatches: ReviewMatch[] = job && job.results.length > 0
      ? job.results.flatMap((ch) => ch.matches.map((m) => ({ ...m, chapterId: ch.chapterId, chapterTitle: ch.chapterTitle })))
      : this.chapterMatches();
    const localStyleMatches = this.chapterMatches().filter((match) => match.ruleId.startsWith('AI_STYLE:'));
    const list = [...new Map([...jobMatches, ...localStyleMatches].map((match) => [match.id, match])).values()];
    const ignoredIds = this.ignoredOccurrences();
    const ignoredW = this.ignoredWords();
    return list.filter((m) => !ignoredIds.has(m.id) && !ignoredW.has((m.matchedText || '').toLowerCase()));
  });

  protected readonly visibleReviewMatches = computed(() => {
    const filter = this.reviewFilter();
    const all = this.allMatchesForFilter();
    return filter === 'all' ? all : all.filter((m) => m.category === filter);
  });

  protected readonly totalReviewCount = computed(() => this.allMatchesForFilter().length);

  protected readonly filteredDictionaryTerms = computed(() => {
    const q = this.dictSearch().trim().toLowerCase();
    const list = this.dictTab() === 'personal' ? this.personalTerms() : this.workTerms();
    return q ? list.filter((t) => t.term.toLowerCase().includes(q)) : list;
  });

  protected readonly editorVersion = signal(1);
  protected readonly editorText = signal('');
  protected readonly saveStatus = signal('Pronto');
  protected readonly autosaveEnabled = signal(this.readAutosavePreference());
  protected readonly recoveredDraftNotice = signal('');
  protected readonly shortcutsOpen = signal(false);
  protected readonly wordCount = signal(0);
  protected readonly characterCount = signal(0);
  protected readonly pageCount = signal(1);
  protected readonly pageNumbers = computed(() => Array.from({ length: this.pageCount() }, (_, i) => i + 1));
  protected readonly editingChapterTitle = signal(false);
  protected readonly chapterTitleDraft = signal('');
  private readonly chapterTitleInput = viewChild<ElementRef<HTMLInputElement>>('chapterTitleInput');

  private readAutosavePreference(): boolean {
    try {
      return localStorage.getItem('bear-lore.manuscript.autosave') !== 'false';
    } catch {
      return true;
    }
  }

  protected toggleAutosave(): void {
    const enabled = !this.autosaveEnabled();
    this.autosaveEnabled.set(enabled);
    try {
      localStorage.setItem('bear-lore.manuscript.autosave', String(enabled));
    } catch {
      // The preference remains available for the current session if storage is unavailable.
    }
    if (this.autosaveTimer) {
      clearTimeout(this.autosaveTimer);
      this.autosaveTimer = null;
    }
    const chapter = this.selectedChapter();
    if (enabled && chapter && this.saveStatus() === 'Rascunho') {
      this.scheduleChapterAutosave(chapter.id, this.editor?.getText() ?? this.editorText());
    }
  }
  protected readonly editingWorkTitle = signal(false);
  protected readonly workTitleInlineDraft = signal('');
  private readonly workTitleInput = viewChild<ElementRef<HTMLInputElement>>('workTitleInput');
  protected readonly hfPreviewTarget = signal<'header' | 'footer'>('header');
  protected readonly hfPreviewPage = signal<'first' | 'even' | 'odd'>('even');

  protected readonly orderedChapters = computed<Array<{ chapter: SectionNode; part: SectionNode | null }>>(() => {
    const out = this.outline();
    if (!out) return [];
    const list: Array<{ chapter: SectionNode; part: SectionNode | null }> = [];
    for (const part of out.parts) {
      for (const ch of part.children || []) {
        list.push({ chapter: ch, part });
      }
    }
    for (const ch of out.chapters) {
      list.push({ chapter: ch, part: null });
    }
    return list;
  });

  protected readonly currentChapterIndex = computed(() => {
    const id = this.selectedChapter()?.id;
    if (!id) return -1;
    return this.orderedChapters().findIndex((item) => item.chapter.id === id);
  });

  protected readonly prevChapter = computed(() => {
    const idx = this.currentChapterIndex();
    return idx > 0 ? this.orderedChapters()[idx - 1] : null;
  });

  protected readonly nextChapter = computed(() => {
    const idx = this.currentChapterIndex();
    const list = this.orderedChapters();
    return idx >= 0 && idx < list.length - 1 ? list[idx + 1] : null;
  });
  protected readonly zoomPercent = signal<number>(this.loadInitialZoom());

  private loadInitialZoom(): number {
    if (typeof localStorage === 'undefined') return 100;
    const raw = Number(localStorage.getItem('bear-lore.editor-zoom'));
    return Number.isFinite(raw) && raw >= 50 && raw <= 200 ? raw : 100;
  }

  protected zoomOut(): void {
    this.setZoom(this.zoomPercent() - 10);
  }

  protected zoomIn(): void {
    this.setZoom(this.zoomPercent() + 10);
  }

  protected resetZoom(): void {
    this.setZoom(100);
  }

  private setZoom(next: number): void {
    const clamped = Math.max(50, Math.min(200, Math.round(next)));
    this.zoomPercent.set(clamped);
    if (typeof localStorage !== 'undefined') {
      localStorage.setItem('bear-lore.editor-zoom', String(clamped));
    }
    requestAnimationFrame(() => this.updatePageCount());
  }

  protected readonly pagePresets = PAGE_PRESETS;
  protected readonly pageConfig = signal<PagePreset>(PAGE_PRESETS[0]);
  protected readonly pageDraft = signal<PagePreset>({ ...PAGE_PRESETS[0], headerFooter: { ...DEFAULT_HEADER_FOOTER } });
  protected readonly pageSettingsModalOpen = signal(false);
  protected readonly pageSettingsTab = signal<'layout' | 'margins' | 'paragraphs' | 'headers' | 'templates' | 'opening'>('layout');
  protected readonly bookFontOptions = BOOK_FONT_OPTIONS;
  protected readonly bookTypography = signal<TypographyConfig>({ ...DEFAULT_BOOK_TYPOGRAPHY });
  protected readonly typographyDraft = signal<TypographyConfig>({ ...DEFAULT_BOOK_TYPOGRAPHY });
  protected readonly reusableStyles = signal<ReusableParagraphStyle[]>([]);
  protected readonly newStyleName = signal('');

  protected readonly layoutMenuOpen = signal(false);
  protected readonly layoutMenuPos = signal<{ left: number; top: number; maxHeight: number }>({ left: 16, top: 120, maxHeight: 420 });
  protected readonly manuscriptDefaultLayout = signal<PageLayout>(clonePageLayout(DEFAULT_PAGE_LAYOUT));
  protected readonly manuscriptChapterOpening = signal<ChapterOpeningConfig>({ ...DEFAULT_CHAPTER_OPENING });
  protected readonly editorialTemplates = signal<EditorialTemplate[]>([]);
  protected readonly renderedPages = signal<RenderedPageInfo[]>([{
    pageNumber: 1,
    logicalNumber: 1,
    topCss: '0cm',
    widthCm: 14,
    heightCm: 21,
    topCm: 2,
    bottomCm: 2,
    leftCm: 2,
    rightCm: 1.8,
    layout: clonePageLayout(DEFAULT_PAGE_LAYOUT),
    templateName: 'Página normal',
    isBlankParity: false,
    sectionStartPos: 0,
    firstContentPos: null,
  }]);
  protected readonly activePageNumber = signal(1);
  protected readonly chapterPageCounts = signal<Record<string, number>>({});
  protected readonly previousChaptersPageOffset = computed(() => {
    const curId = this.selectedChapter()?.id;
    if (!curId) return 0;
    const msId = this.manuscriptId();
    let stored: Record<string, number> = this.chapterPageCounts();
    if (msId && Object.keys(stored).length === 0) {
      try {
        const raw = localStorage.getItem(`bear-lore:page-counts:${msId}`);
        if (raw) stored = JSON.parse(raw) as Record<string, number>;
      } catch { /* ignore */ }
    }
    let offset = 0;
    for (const item of this.orderedChapters()) {
      if (item.chapter.id === curId) break;
      const cached = stored[item.chapter.id];
      const est = typeof cached === 'number' && cached > 0 ? cached : 1;
      offset += est;
    }
    return offset;
  });
  protected readonly totalChapterEndPage = computed(() => {
    const pages = this.renderedPages();
    const last = pages[pages.length - 1];
    return last?.logicalNumber ?? (this.previousChaptersPageOffset() + this.pageCount());
  });
  protected readonly activePageTemplateName = computed(() => {
    const pages = this.renderedPages();
    const cur = pages.find((p) => p.logicalNumber === this.activePageNumber() || p.pageNumber === this.activePageNumber());
    return cur?.templateName || 'Página normal';
  });
  protected readonly layoutScope = signal<LayoutScope>('current-section');
  protected readonly layoutDraft = signal<PageLayout>(clonePageLayout(DEFAULT_PAGE_LAYOUT));
  protected readonly selectedTemplateIdDraft = signal('');
  protected readonly openingDraft = signal<ChapterOpeningConfig>({ ...DEFAULT_CHAPTER_OPENING });
  protected readonly applyOpeningAsWorkDefault = signal(false);
  protected readonly customTemplateName = signal('');
  protected readonly layoutError = signal('');
  protected readonly exportModalOpen = signal(false);
  protected readonly exportFormatDraft = signal<'docx' | 'pdf' | 'epub' | 'markdown'>('docx');
  protected readonly exportScopeMode = signal<'all' | 'range' | 'custom'>('all');
  protected readonly exportRangeFrom = signal(1);
  protected readonly exportRangeTo = signal(1);
  protected readonly exportSelectedIds = signal<string[]>([]);
  protected readonly exporting = signal(false);
  protected readonly showFormattingMarks = signal(false);
  protected readonly showBreakMarkers = signal(false);
  protected readonly formatPainterArmed = signal(false);
  protected readonly highlightColor = signal('#fff176');
  private formatPainterSnapshot: FormatPainterSnapshot | null = null;

  protected readonly footnotes = signal<FootnoteItem[]>([]);
  protected readonly footnoteModalOpen = signal(false);
  protected readonly footnoteDraft = signal('');
  protected readonly footnoteError = signal('');
  protected readonly editingFootnoteId = signal<string | null>(null);

  protected readonly chapterBreadcrumb = computed(() => {
    const parts = ['MANUSCRITO', this.selectedPartName()].filter(Boolean);
    return parts.join(' / ');
  });

  protected readonly sectionModalLabel = computed(() => {
    return this.sectionModalType() === 'PART' ? 'Nova parte' : 'Novo capítulo';
  });

  private autosaveTimer: ReturnType<typeof setTimeout> | null = null;
  private reviewDebounceTimer: ReturnType<typeof setTimeout> | null = null;
  private reviewPollTimer: ReturnType<typeof setTimeout> | null = null;
  private reviewDocSeq = 0;
  private editor: Editor | null = null;
  private isPaginating = false;
  private lastObservedWidth = 0;
  private wasHidden = true;

  protected readonly editorCommands: EditorCommand[] = [
    { id: 'bold', label: 'Negrito', shortcut: 'Ctrl+N', icon: 'format_bold', run: () => this.editorChain()?.toggleBold().run() },
    { id: 'italic', label: 'Itálico', shortcut: 'Ctrl+I', icon: 'format_italic', run: () => this.editorChain()?.toggleItalic().run() },
    { id: 'underline', label: 'Sublinhado', shortcut: 'Ctrl+U', icon: 'format_underlined', run: () => this.editorChain()?.toggleUnderline().run() },
    { id: 'save', label: 'Salvar', shortcut: 'Ctrl+S', icon: 'save', run: () => this.saveNow() },
    { id: 'paragraph', label: 'Parágrafo', shortcut: 'Ctrl+0', icon: 'format_paragraph', run: () => this.editorChain()?.setParagraph().run() },
    { id: 'heading1', label: 'Título 1', shortcut: 'Ctrl+Alt+1', icon: 'title', run: () => this.editorChain()?.toggleHeading({ level: 1 }).run() },
    { id: 'heading2', label: 'Título 2', shortcut: 'Ctrl+Alt+2', icon: 'title', run: () => this.editorChain()?.toggleHeading({ level: 2 }).run() },
    { id: 'heading3', label: 'Título 3', shortcut: 'Ctrl+Alt+3', icon: 'title', run: () => this.editorChain()?.toggleHeading({ level: 3 }).run() },
    { id: 'indentFirstLine', label: 'Recuo na primeira linha', shortcut: 'Ctrl+M', icon: 'format_indent_increase', run: () => this.editorChain()?.updateAttributes('paragraph', { indent: true }).run() },
    { id: 'noIndent', label: 'Sem recuo', shortcut: 'Ctrl+Shift+M', icon: 'format_indent_decrease', run: () => this.editorChain()?.updateAttributes('paragraph', { indent: false }).run() },
    { id: 'alignLeft', label: 'Alinhar à esquerda', shortcut: 'Ctrl+L', icon: 'format_align_left', run: () => this.editorChain()?.setTextAlign('left').run() },
    { id: 'alignCenter', label: 'Centralizar', shortcut: 'Ctrl+E', icon: 'format_align_center', run: () => this.editorChain()?.setTextAlign('center').run() },
    { id: 'alignRight', label: 'Alinhar à direita', shortcut: 'Ctrl+R', icon: 'format_align_right', run: () => this.editorChain()?.setTextAlign('right').run() },
    { id: 'alignJustify', label: 'Justificar', shortcut: 'Ctrl+J', icon: 'format_align_justify', run: () => this.editorChain()?.setTextAlign('justify').run() },
    { id: 'emdash', label: 'Inserir travessão', shortcut: 'Shift+Alt+- / Ctrl+Alt+-', icon: 'remove', run: () => this.editorChain()?.insertContent('—').run() },
    { id: 'lineBreak', label: 'Quebra de linha', shortcut: 'Shift+Enter', icon: 'subdirectory_arrow_right', run: () => this.editorChain()?.setHardBreak().run() },
    { id: 'pageBreak', label: 'Quebra de página', shortcut: 'Ctrl+Enter', icon: 'note_add', run: () => this.insertEditorialBreak('page') },
    { id: 'footnote', label: 'Nota de rodapé', shortcut: 'Ctrl+Alt+F', icon: 'superscript', run: () => this.openFootnoteModal() },
    { id: 'bulletList', label: 'Lista não numerada', shortcut: 'Ctrl+Shift+8', icon: 'format_list_bulleted', run: () => this.editorChain()?.toggleBulletList().run() },
    { id: 'orderedList', label: 'Lista numerada', shortcut: 'Ctrl+Shift+7', icon: 'format_list_numbered', run: () => this.editorChain()?.toggleOrderedList().run() },
    { id: 'clearFormatting', label: 'Limpar formatação', shortcut: 'Ctrl+Espaço', icon: 'format_clear', run: () => this.editorChain()?.unsetAllMarks().clearNodes().run() },
    { id: 'undo', label: 'Desfazer', shortcut: 'Ctrl+Z', icon: 'undo', run: () => this.editorChain()?.undo().run() },
    { id: 'redo', label: 'Refazer', shortcut: 'Ctrl+Y', icon: 'redo', run: () => this.editorChain()?.redo().run() },
  ];

  protected readonly toolbarCommands = this.editorCommands.filter((c) => c.id !== 'save');
  protected readonly inlineCommands = this.editorCommands.filter((c) => ['bold', 'italic', 'underline'].includes(c.id));
  protected readonly structureCommands = this.editorCommands.filter((c) => ['paragraph', 'heading1', 'heading2', 'heading3'].includes(c.id));
  protected readonly layoutParagraphCommands = this.editorCommands.filter((c) => ['indentFirstLine', 'noIndent'].includes(c.id));
  protected readonly alignCommands = this.editorCommands.filter((c) => ['alignLeft', 'alignCenter', 'alignRight', 'alignJustify'].includes(c.id));
  protected readonly insertCommands = this.editorCommands.filter((c) => ['emdash', 'lineBreak', 'pageBreak', 'footnote', 'clearFormatting'].includes(c.id));
  protected readonly historyCommands = this.editorCommands.filter((c) => ['undo', 'redo'].includes(c.id));

  constructor() {
    effect(() => {
      const toolbar = this.editorToolbar()?.nativeElement;
      if (!toolbar || typeof ResizeObserver === 'undefined') return;
      const measureOverflow = () => {
        const wasCompact = toolbar.classList.contains('compact-toolbar');
        toolbar.classList.remove('compact-toolbar');
        toolbar.classList.add('measure-overflow');
        const needsCompactMode = toolbar.scrollWidth > toolbar.clientWidth + 6;
        toolbar.classList.remove('measure-overflow');
        if (wasCompact) toolbar.classList.add('compact-toolbar');
        this.autoCompactToolbar.set(needsCompactMode);
      };
      const observer = new ResizeObserver(measureOverflow);
      observer.observe(toolbar);
      measureOverflow();
      this.destroyRef.onDestroy(() => observer.disconnect());
    });

    this.route.paramMap.subscribe((params) => {
      const id = params.get('workId');
      this.workId.set(id);
      if (id) {
        this.loadWorkAndOutline(id);
      } else {
        this.resetEditorState();
        this.loadWorks();
      }
    });

    effect(() => {
      const wsId = this.state.activeWorkspaceId();
      if (!this.workId() && wsId) {
        this.loadWorks();
      }
    });

    effect(() => {
      const host = this.editorHost()?.nativeElement;
      if (this.workId() && host && !this.editor) {
        this.initializeEditor(host);
      }
      if (!this.workId() && this.editor) {
        this.editor.destroy();
        this.editor = null;
      }
    });

    this.destroyRef.onDestroy(() => {
      if (this.autosaveTimer) clearTimeout(this.autosaveTimer);
      if (this.reviewDebounceTimer) clearTimeout(this.reviewDebounceTimer);
      if (this.reviewPollTimer) clearTimeout(this.reviewPollTimer);
      this.editor?.destroy();
    });
  }

  protected loadWorks(): void {
    if (!this.state.activeWorkspaceId()) {
      this.works.set([]);
      this.worksLoading.set(false);
      this.worksError.set('');
      return;
    }
    this.worksLoading.set(true);
    this.worksError.set('');
    this.http.get<{ items: Work[] }>('/api/works').subscribe({
      next: (res) => {
        this.works.set(res.items ?? []);
        this.worksLoading.set(false);
      },
      error: () => {
        this.worksError.set('Não foi possível carregar os manuscritos deste workspace.');
        this.worksLoading.set(false);
      },
    });
  }

  protected openWork(id: string): void {
    void this.router.navigate(['/manuscritos', id]);
  }

  protected formatChapterCount(count?: number): string {
    const n = count ?? 0;
    return n === 1 ? '1 capítulo' : `${n} capítulos`;
  }

  protected openImportModal(): void {
    this.importSelectedFile.set(null);
    this.importTitleDraft.set('');
    this.importGenreDraft.set('Ficção');
    this.importAuthorsDraft.set('');
    this.importPreview.set(null);
    this.importChaptersDraft.set([]);
    this.importError.set('');
    this.importModalOpen.set(true);
  }

  protected closeImportModal(): void {
    if (this.importBusy()) return;
    this.importModalOpen.set(false);
    this.importError.set('');
  }

  protected resetImportPreview(): void {
    if (this.importBusy()) return;
    this.importPreview.set(null);
    this.importChaptersDraft.set([]);
    this.importError.set('');
  }

  protected onImportFileSelected(event: Event): void {
    const input = event.target as HTMLInputElement | null;
    const file = input?.files?.[0] ?? null;
    this.importError.set('');
    if (file) {
      const sizeError = this.validateImportFileSize(file);
      if (sizeError) {
        this.importSelectedFile.set(null);
        this.importError.set(sizeError);
        return;
      }
      if (!this.importTitleDraft().trim()) {
        this.importTitleDraft.set(file.name.replace(/\.[^.]+$/, ''));
      }
    }
    this.importSelectedFile.set(file);
  }

  private validateImportFileSize(file: File): string | null {
    const name = file.name.toLowerCase();
    const isBinary = name.endsWith('.docx') || name.endsWith('.pdf');
    const maxBytes = isBinary ? 90 * 1024 * 1024 : 120 * 1024 * 1024;
    if (file.size > maxBytes) {
      const maxMB = Math.round(maxBytes / (1024 * 1024));
      const actualMB = (file.size / (1024 * 1024)).toFixed(1).replace('.', ',');
      return `O arquivo "${file.name}" (${actualMB} MB) excede o limite máximo de ${maxMB} MB para importação.`;
    }
    return null;
  }

  protected async analyzeImportFile(): Promise<void> {
    const file = this.importSelectedFile();
    if (!file || this.importBusy()) return;
    const sizeError = this.validateImportFileSize(file);
    if (sizeError) {
      this.importError.set(sizeError);
      return;
    }
    this.importBusy.set(true);
    this.importError.set('');
    try {
      const name = file.name.toLowerCase();
      const proposedTitle = this.importTitleDraft().trim() || file.name.replace(/\.[^.]+$/, '') || 'Obra Importada';
      this.importTitleDraft.set(proposedTitle);
      const session = await new Promise<{ csrfToken: string }>((resolve, reject) => {
        this.state.getTechnicalSession().subscribe({ next: resolve, error: reject });
      });
      const headers = { 'X-CSRF-Token': session.csrfToken };

      let blocks: ImportBlock[] = [];
      if (name.endsWith('.docx')) {
        const contentBase64 = await this.readFileAsBase64(file);
        const extracted = await new Promise<{ blocks?: ImportBlock[] }>((resolve, reject) => {
          this.http.post<{ blocks?: ImportBlock[] }>('/api/imports/extract-docx', { contentBase64 }, { headers }).subscribe({ next: resolve, error: reject });
        });
        blocks = extracted.blocks ?? [];
      } else if (name.endsWith('.pdf')) {
        const contentBase64 = await this.readFileAsBase64(file);
        const extracted = await new Promise<{ status?: string; blocks?: ImportBlock[] }>((resolve, reject) => {
          this.http.post<{ status?: string; blocks?: ImportBlock[] }>('/api/imports/extract-pdf', { contentBase64 }, { headers }).subscribe({ next: resolve, error: reject });
        });
        if (extracted.status === 'PROTECTED') {
          this.importError.set('Este PDF está protegido por senha e não pode ser importado.');
          this.importBusy.set(false);
          return;
        }
        if (extracted.status === 'SCANNED_NEEDS_OCR') {
          this.importError.set('Este PDF parece digitalizado (imagem sem texto selecionável). Converta para DOCX/TXT ou PDF textual.');
          this.importBusy.set(false);
          return;
        }
        blocks = extracted.blocks ?? [];
      } else {
        const rawText = await file.text();
        blocks = this.parseTextOrMarkdownToBlocks(rawText, name.endsWith('.md'));
      }

      if (blocks.length === 0) {
        this.importError.set('Nenhum parágrafo ou bloco de texto foi encontrado no arquivo.');
        this.importBusy.set(false);
        return;
      }

      const preview = await new Promise<ImportPreviewResponse>((resolve, reject) => {
        this.http.post<ImportPreviewResponse>('/api/imports/previews', { proposedTitle, blocks }, { headers }).subscribe({ next: resolve, error: reject });
      });
      this.importPreview.set(preview);
      this.importTitleDraft.set(preview.proposedTitle);
      this.importChaptersDraft.set(preview.chapters.map((c) => ({ ...c })));
      this.importBusy.set(false);
    } catch (err: unknown) {
      this.importBusy.set(false);
      const status = (err as { status?: number } | null)?.status;
      if (status === 413) {
        this.importError.set('O arquivo enviado excede o tamanho máximo permitido pelo servidor (128 MB).');
      } else {
        this.importError.set('Não foi possível analisar o arquivo. Verifique o formato e tente novamente.');
      }
    }
  }

  private parseTextOrMarkdownToBlocks(raw: string, isMarkdown: boolean): ImportBlock[] {
    const normalized = raw.replace(/\r\n/g, '\n').replace(/\r/g, '\n');
    const chunks = normalized.split(/\n\s*\n+/).map((c) => c.trim()).filter(Boolean);
    const out: ImportBlock[] = [];
    for (const chunk of chunks) {
      const lines = chunk.split('\n').map((l) => l.trim()).filter(Boolean);
      for (const line of lines) {
        const text = isMarkdown ? line.replace(/^#{1,6}\s+/, '').trim() : line;
        if (text) {
          out.push({ blockId: `b-${out.length + 1}`, text });
        }
      }
    }
    return out;
  }

  private readFileAsBase64(file: File): Promise<string> {
    return new Promise((resolve, reject) => {
      const reader = new FileReader();
      reader.onload = () => {
        const result = typeof reader.result === 'string' ? reader.result : '';
        const commaIdx = result.indexOf(',');
        resolve(commaIdx >= 0 ? result.slice(commaIdx + 1) : result);
      };
      reader.onerror = () => reject(reader.error);
      reader.readAsDataURL(file);
    });
  }

  protected updateImportChapterTitle(index: number, title: string): void {
    this.importChaptersDraft.update((list) => list.map((ch, idx) => (idx === index ? { ...ch, title } : ch)));
  }

  protected mergeImportChapterWithPrevious(index: number): void {
    if (index <= 0) return;
    this.importChaptersDraft.update((list) => {
      if (index >= list.length) return list;
      const prev = list[index - 1];
      const curr = list[index];
      const merged: ImportChapterPlan = {
        ...prev,
        endBlockIndex: curr.endBlockIndex,
      };
      return [...list.slice(0, index - 1), merged, ...list.slice(index + 1)];
    });
  }

  protected importChapterSnippet(ch: ImportChapterPlan): string {
    const blocks = this.importPreview()?.blocks ?? [];
    for (let i = ch.startBlockIndex; i <= ch.endBlockIndex && i < blocks.length; i++) {
      const txt = blocks[i]?.text?.trim();
      if (txt && txt !== ch.title.trim()) return txt;
    }
    return blocks[ch.startBlockIndex]?.text ?? '';
  }

  protected async commitImportPreview(): Promise<void> {
    const preview = this.importPreview();
    if (!preview || this.importBusy()) return;
    const title = this.importTitleDraft().trim();
    if (!title) {
      this.importError.set('Informe o título da obra.');
      return;
    }
    const chapters = this.importChaptersDraft().map((c) => ({ ...c, title: c.title.trim() || 'Capítulo' }));
    this.importBusy.set(true);
    this.importError.set('');
    try {
      const session = await new Promise<{ csrfToken: string }>((resolve, reject) => {
        this.state.getTechnicalSession().subscribe({ next: resolve, error: reject });
      });
      const headers = { 'X-CSRF-Token': session.csrfToken };

      await new Promise((resolve, reject) => {
        this.http.patch(`/api/imports/previews/${preview.id}/chapters`, {
          proposedTitle: title,
          chapters,
          expectedVersion: preview.version,
        }, { headers }).subscribe({ next: resolve, error: reject });
      });

      const authors = this.importAuthorsDraft()
        .split(',')
        .map((a) => a.trim())
        .filter(Boolean);
      const genre = this.importGenreDraft().trim() || 'Ficção';

      const committed = await new Promise<{ workId: string }>((resolve, reject) => {
        this.http.post<{ workId: string }>(`/api/imports/previews/${preview.id}/commit`, {
          title,
          genre,
          authors,
          idempotencyKey: `ui-${preview.id}`,
        }, { headers }).subscribe({ next: resolve, error: reject });
      });

      this.importBusy.set(false);
      this.importModalOpen.set(false);
      this.importPreview.set(null);
      await this.router.navigate(['/manuscritos', committed.workId]);
    } catch {
      this.importBusy.set(false);
      this.importError.set('Não foi possível concluir a importação do manuscrito.');
    }
  }

  protected openDuplicateWorkModal(work: Work): void {
    this.duplicateWorkError.set('');
    this.duplicateWorkTarget.set(work);
  }

  protected closeDuplicateWorkModal(): void {
    if (this.duplicatingWork()) return;
    this.duplicateWorkTarget.set(null);
    this.duplicateWorkError.set('');
  }

  protected confirmDuplicateWork(): void {
    const target = this.duplicateWorkTarget();
    if (!target || this.duplicatingWork()) return;
    this.duplicatingWork.set(true);
    this.duplicateWorkError.set('');
    this.state.getTechnicalSession().subscribe({
      next: (session) => {
        this.http.post<Work>(`/api/works/${target.id}/duplicate`, {}, { headers: { 'X-CSRF-Token': session.csrfToken } }).subscribe({
          next: (copy) => {
            this.duplicatingWork.set(false);
            this.duplicateWorkTarget.set(null);
            this.works.update((list) => [copy, ...list]);
          },
          error: () => {
            this.duplicatingWork.set(false);
            this.duplicateWorkError.set('Não foi possível duplicar o manuscrito.');
          },
        });
      },
      error: () => {
        this.duplicatingWork.set(false);
        this.duplicateWorkError.set('Sua sessão expirou. Entre novamente.');
      },
    });
  }

  protected openRemovePartModal(part: SectionNode): void {
    this.removePartError.set('');
    this.removePartTarget.set(part);
  }

  protected closeRemovePartModal(): void {
    if (this.removingPart()) return;
    this.removePartTarget.set(null);
    this.removePartError.set('');
  }

  protected confirmRemovePart(): void {
    const target = this.removePartTarget();
    const msId = this.manuscriptId();
    if (!target || !msId || this.removingPart()) return;
    if (this.saveStatus() === 'Rascunho') this.saveNow();
    this.removingPart.set(true);
    this.removePartError.set('');
    this.state.getTechnicalSession().subscribe({
      next: (session) => {
        this.http.post(`/api/sections/${target.id}/archive`, {}, { headers: { 'X-CSRF-Token': session.csrfToken } }).subscribe({
          next: () => {
            this.removingPart.set(false);
            this.removePartTarget.set(null);
            if (this.selectedPartId() === target.id) {
              this.selectedPartId.set(null);
            }
            this.fetchOutline(msId, false);
          },
          error: () => {
            this.removingPart.set(false);
            this.removePartError.set('Não foi possível remover o separador de parte.');
          },
        });
      },
      error: () => {
        this.removingPart.set(false);
        this.removePartError.set('Sua sessão expirou. Entre novamente.');
      },
    });
  }

  protected openMoveChapterModal(chapter: SectionNode, part: SectionNode | null): void {
    this.moveChapterError.set('');
    this.moveChapterDestPartId.set(part?.id ?? '');
    this.moveChapterTarget.set({ chapter, currentPartId: part?.id ?? null });
  }

  protected closeMoveChapterModal(): void {
    if (this.reorderingSection()) return;
    this.moveChapterTarget.set(null);
    this.moveChapterError.set('');
  }

  protected confirmMoveChapter(): void {
    const target = this.moveChapterTarget();
    const msId = this.manuscriptId();
    const out = this.outline();
    if (!target || !msId || !out || this.reorderingSection()) return;
    const destId = this.moveChapterDestPartId() || null;
    if (destId === target.currentPartId) {
      this.closeMoveChapterModal();
      return;
    }
    if (this.saveStatus() === 'Rascunho') this.saveNow();
    const destSiblings = destId
      ? (out.parts.find((p) => p.id === destId)?.children ?? [])
      : out.chapters;
    this.reorderingSection.set(true);
    this.moveChapterError.set('');
    this.state.getTechnicalSession().subscribe({
      next: (session) => {
        this.http.put<SectionNode>(
          `/api/sections/${target.chapter.id}/position`,
          { parentId: destId, position: destSiblings.length, expectedVersion: target.chapter.version },
          { headers: { 'X-CSRF-Token': session.csrfToken } },
        ).subscribe({
          next: () => {
            this.reorderingSection.set(false);
            this.moveChapterTarget.set(null);
            if (this.selectedChapter()?.id === target.chapter.id) {
              this.selectedPartId.set(destId);
            }
            this.fetchOutline(msId, false);
          },
          error: () => {
            this.reorderingSection.set(false);
            this.moveChapterError.set('Não foi possível mover o capítulo.');
          },
        });
      },
      error: () => {
        this.reorderingSection.set(false);
        this.moveChapterError.set('Sua sessão expirou. Entre novamente.');
      },
    });
  }

  protected movePart(part: SectionNode, delta: -1 | 1): void {
    const out = this.outline();
    const msId = this.manuscriptId();
    if (!out || !msId || this.reorderingSection()) return;
    const idx = out.parts.findIndex((p) => p.id === part.id);
    const nextIdx = idx + delta;
    if (idx < 0 || nextIdx < 0 || nextIdx >= out.parts.length) return;
    if (this.saveStatus() === 'Rascunho') this.saveNow();
    this.reorderingSection.set(true);
    this.state.getTechnicalSession().subscribe({
      next: (session) => {
        this.http.put<SectionNode>(
          `/api/sections/${part.id}/position`,
          { parentId: null, position: nextIdx, expectedVersion: part.version },
          { headers: { 'X-CSRF-Token': session.csrfToken } },
        ).subscribe({
          next: () => {
            this.reorderingSection.set(false);
            this.fetchOutline(msId, false);
          },
          error: () => this.reorderingSection.set(false),
        });
      },
      error: () => this.reorderingSection.set(false),
    });
  }

  protected moveChapter(chapter: SectionNode, part: SectionNode | null, delta: -1 | 1): void {
    const out = this.outline();
    const msId = this.manuscriptId();
    if (!out || !msId || this.reorderingSection()) return;
    const list = part ? (part.children ?? []) : out.chapters;
    const idx = list.findIndex((c) => c.id === chapter.id);
    const nextIdx = idx + delta;
    if (idx < 0 || nextIdx < 0 || nextIdx >= list.length) return;
    if (this.saveStatus() === 'Rascunho') this.saveNow();
    this.reorderingSection.set(true);
    this.state.getTechnicalSession().subscribe({
      next: (session) => {
        this.http.put<SectionNode>(
          `/api/sections/${chapter.id}/position`,
          { parentId: part?.id ?? null, position: nextIdx, expectedVersion: chapter.version },
          { headers: { 'X-CSRF-Token': session.csrfToken } },
        ).subscribe({
          next: () => {
            this.reorderingSection.set(false);
            this.fetchOutline(msId, false);
          },
          error: () => this.reorderingSection.set(false),
        });
      },
      error: () => this.reorderingSection.set(false),
    });
  }

  protected openDeleteChapterModal(chapter: SectionNode): void {
    this.deleteChapterError.set('');
    this.deleteChapterTarget.set(chapter);
  }

  protected closeDeleteChapterModal(): void {
    if (this.deletingChapter()) return;
    this.deleteChapterTarget.set(null);
    this.deleteChapterError.set('');
  }

  protected confirmDeleteChapter(): void {
    const target = this.deleteChapterTarget();
    const msId = this.manuscriptId();
    if (!target || !msId || this.deletingChapter()) return;
    this.deletingChapter.set(true);
    this.deleteChapterError.set('');
    this.state.getTechnicalSession().subscribe({
      next: (session) => {
        this.http.post(`/api/sections/${target.id}/archive`, {}, { headers: { 'X-CSRF-Token': session.csrfToken } }).subscribe({
          next: () => {
            this.deletingChapter.set(false);
            this.deleteChapterTarget.set(null);
            if (this.selectedChapter()?.id === target.id) {
              this.selectedChapter.set(null);
              this.editor?.commands.setContent('');
            }
            this.fetchOutline(msId, true);
          },
          error: () => {
            this.deletingChapter.set(false);
            this.deleteChapterError.set('Não foi possível excluir o capítulo.');
          },
        });
      },
      error: () => {
        this.deletingChapter.set(false);
        this.deleteChapterError.set('Sua sessão expirou. Entre novamente.');
      },
    });
  }

  protected openDeleteWorkModal(work: Work): void {
    this.deleteWorkError.set('');
    this.deleteWorkTarget.set(work);
  }

  protected closeDeleteWorkModal(): void {
    if (this.deletingWork()) return;
    this.deleteWorkTarget.set(null);
    this.deleteWorkError.set('');
  }

  protected confirmDeleteWork(): void {
    const target = this.deleteWorkTarget();
    if (!target || this.deletingWork()) return;
    this.deletingWork.set(true);
    this.deleteWorkError.set('');
    this.state.getTechnicalSession().subscribe({
      next: (session) => {
        this.http.post(`/api/works/${target.id}/archive`, {}, { headers: { 'X-CSRF-Token': session.csrfToken } }).subscribe({
          next: () => {
            this.deletingWork.set(false);
            this.deleteWorkTarget.set(null);
            this.works.update((list) => list.filter((w) => w.id !== target.id));
          },
          error: () => {
            this.deletingWork.set(false);
            this.deleteWorkError.set('Não foi possível apagar o manuscrito.');
          },
        });
      },
      error: () => {
        this.deletingWork.set(false);
        this.deleteWorkError.set('Sua sessão expirou. Entre novamente.');
      },
    });
  }

  protected backToList(): void {
    void this.router.navigate(['/manuscritos']);
  }

  protected openCreateWorkModal(): void {
    this.workTitleDraft.set('');
    this.workGenreDraft.set('');
    this.workAuthorsDraft.set(['']);
    this.createWorkError.set('');
    this.createWorkModalOpen.set(true);
  }

  protected closeCreateWorkModal(): void {
    this.createWorkModalOpen.set(false);
    this.createWorkError.set('');
  }

  protected addAuthorField(): void {
    this.workAuthorsDraft.update((list) => [...list, '']);
  }

  protected removeAuthorField(index: number): void {
    this.workAuthorsDraft.update((list) => list.filter((_, i) => i !== index));
  }

  protected updateAuthorField(index: number, value: string): void {
    this.workAuthorsDraft.update((list) => list.map((item, i) => (i === index ? value : item)));
  }

  protected createWork(): void {
    if (!this.state.activeWorkspaceId()) {
      this.createWorkError.set('Selecione ou crie um workspace antes de criar um manuscrito.');
      return;
    }
    const title = this.workTitleDraft().trim();
    const genre = this.workGenreDraft().trim();
    const authors = this.workAuthorsDraft().map((a) => a.trim()).filter(Boolean);
    if (!title) {
      this.createWorkError.set('Informe o nome do manuscrito.');
      return;
    }
    if (!genre) {
      this.createWorkError.set('Informe o gênero do manuscrito.');
      return;
    }
    if (authors.length === 0 || authors.length !== this.workAuthorsDraft().length) {
      this.createWorkError.set('Informe todos os autores ou remova os campos vazios.');
      return;
    }
    this.creatingWork.set(true);
    this.createWorkError.set('');
    this.state.getTechnicalSession().subscribe({
      next: (session) => {
        this.http.post<Work>('/api/works', { title, genre, authors }, { headers: { 'X-CSRF-Token': session.csrfToken } }).subscribe({
          next: (work) => {
            this.http.post(`/api/works/${work.id}/manuscript`, {}, { headers: { 'X-CSRF-Token': session.csrfToken } }).subscribe({
              next: () => {
                this.creatingWork.set(false);
                this.closeCreateWorkModal();
                this.openWork(work.id);
              },
              error: () => {
                this.creatingWork.set(false);
                this.closeCreateWorkModal();
                this.openWork(work.id);
              },
            });
          },
          error: () => {
            this.creatingWork.set(false);
            this.createWorkError.set('Não foi possível criar o manuscrito. Verifique os dados.');
          },
        });
      },
      error: () => {
        this.creatingWork.set(false);
        this.createWorkError.set('Sua sessão expirou. Entre novamente.');
      },
    });
  }

  protected loadWorkAndOutline(workId: string): void {
    this.outlineLoading.set(true);
    this.outlineError.set('');
    this.selectedChapter.set(null);
    this.http.get<Work>(`/api/works/${workId}`).subscribe({
      next: (work) => {
        this.activeWork.set(work);
        this.loadPageConfig(work.id);
        this.loadBookTypography(work.id);
        this.loadReviewPreferences(work.id);
        this.state.getTechnicalSession().subscribe({
          next: (session) => {
            this.http.post<{ id: string }>(`/api/works/${workId}/manuscript`, {}, { headers: { 'X-CSRF-Token': session.csrfToken } }).subscribe({
              next: (ms) => {
                this.manuscriptId.set(ms.id);
                this.loadManuscriptLayoutAndTemplates(ms.id);
                const querySectionId = this.route.snapshot.queryParamMap.get('sectionId') || undefined;
                const savedSectionId = typeof localStorage !== 'undefined' ? (localStorage.getItem(`bear-lore.lastSection.${workId}`) || undefined) : undefined;
                const targetSectionId = querySectionId ?? savedSectionId;
                if (targetSectionId && typeof localStorage !== 'undefined') {
                  try {
                    const rawPara = localStorage.getItem(`bear-lore.lastParagraph.${workId}`);
                    if (rawPara) {
                      const parsed = JSON.parse(rawPara) as { sectionId?: string; text?: string };
                      if (parsed?.sectionId === targetSectionId && parsed?.text) {
                        this.pendingSourceExcerpt = { sectionId: targetSectionId, text: parsed.text };
                      }
                    }
                  } catch {
                    // ignore malformed local cursor cache
                  }
                }
                this.fetchOutline(ms.id, true, targetSectionId);
              },
              error: () => {
                this.outlineError.set('Não foi possível inicializar o manuscrito.');
                this.outlineLoading.set(false);
              },
            });
          },
          error: () => {
            this.outlineError.set('Sua sessão expirou.');
            this.outlineLoading.set(false);
          },
        });
      },
      error: () => {
        this.outlineError.set('Manuscrito não encontrado ou sem permissão.');
        this.outlineLoading.set(false);
      },
    });
  }

  private fetchOutline(manuscriptId: string, autoSelectFirst: boolean, selectChapterId?: string): void {
    this.http.get<ManuscriptOutline>(`/api/manuscripts/${manuscriptId}/outline`).subscribe({
      next: (data) => {
        this.outline.set(data);
        this.outlineLoading.set(false);
        if (selectChapterId) {
          const found = this.findChapterInOutline(data, selectChapterId);
          if (found) {
            this.selectChapter(found.chapter, found.part);
            return;
          }
        }
        if (autoSelectFirst && !this.selectedChapter()) {
          const first = this.findFirstChapter(data);
          if (first) {
            this.selectChapter(first.chapter, first.part);
          }
        }
      },
      error: () => {
        this.outlineError.set('Não foi possível carregar a estrutura do manuscrito.');
        this.outlineLoading.set(false);
      },
    });
  }

  private findFirstChapter(data: ManuscriptOutline): { chapter: SectionNode; part: SectionNode | null } | null {
    for (const part of data.parts) {
      if (part.children && part.children.length > 0) {
        return { chapter: part.children[0], part };
      }
    }
    if (data.chapters.length > 0) {
      return { chapter: data.chapters[0], part: null };
    }
    return null;
  }

  private findChapterInOutline(data: ManuscriptOutline, chapterId: string): { chapter: SectionNode; part: SectionNode | null } | null {
    for (const part of data.parts) {
      const match = (part.children ?? []).find((ch) => ch.id === chapterId);
      if (match) return { chapter: match, part };
    }
    const rootMatch = data.chapters.find((ch) => ch.id === chapterId);
    if (rootMatch) return { chapter: rootMatch, part: null };
    return null;
  }

  protected isCollapsed(id: string): boolean {
    return this.collapsedIds().has(id);
  }

  protected selectPart(part: SectionNode): void {
    this.selectedPartId.set(part.id);
    this.collapsedIds.update((set) => {
      const next = new Set(set);
      if (next.has(part.id)) next.delete(part.id);
      else next.add(part.id);
      return next;
    });
  }

  protected selectChapter(chapter: SectionNode, part: SectionNode | null): void {
    this.reviewDocSeq++;
    this.styleReport.set(null);
    this.styleReviewModel.set('');
    this.stylePatterns.set([]);
    this.styleReviewError.set('');
    this.chapterMatches.set([]);
    this.fullReviewJob.set(null);
    this.editingChapterTitle.set(false);
    this.selectedPartId.set(part?.id ?? null);
    this.selectedPartName.set(part?.title ?? null);
    this.selectedChapter.set(chapter);
    if (typeof localStorage !== 'undefined' && this.workId()) {
      localStorage.setItem(`bear-lore.lastSection.${this.workId()}`, chapter.id);
    }
    this.recoveredDraftNotice.set('');
    this.saveStatus.set('Pronto');
    this.loadChapterNotes(chapter.id);
    this.loadChapterContextualization(chapter.id);

    this.http.get<SceneContentResponse>(`/api/sections/${chapter.id}/content`).subscribe({
      next: (res) => {
        this.editorVersion.set(res.version || chapter.version || 1);
        const subject = this.state.userSubject();
        if (subject) {
          void loadLocalDraft(subject, chapter.id).then((draft) => {
            if (draft && draft.subject === subject && this.selectedChapter()?.id === chapter.id) {
              this.setEditorTextAndCounts(draft.text, this.textToDocument(draft.text));
              this.saveStatus.set('Rascunho');
              this.applyPendingSourceHighlight(chapter.id);
              if (this.autosaveEnabled()) this.scheduleChapterAutosave(chapter.id, draft.text);
              this.recoveredDraftNotice.set('Rascunho local recuperado do navegador.');
              if (this.reviewPrefs().autoReview) this.scheduleAutoReview();
            } else if (this.selectedChapter()?.id === chapter.id) {
              this.setEditorContentFromJson(res.content);
              this.saveStatus.set('Pronto');
              this.applyPendingSourceHighlight(chapter.id);
              if (this.reviewPrefs().autoReview) this.scheduleAutoReview();
            }
          });
        } else {
          this.setEditorContentFromJson(res.content);
          this.saveStatus.set('Pronto');
          this.applyPendingSourceHighlight(chapter.id);
          if (this.reviewPrefs().autoReview) this.scheduleAutoReview();
        }
      },
      error: () => {
        this.editorVersion.set(chapter.version || 1);
        this.setEditorTextAndCounts('', this.textToDocument(''));
      },
    });
  }


  protected scrollTabs(el: HTMLElement | null, delta: number): void {
    if (!el) return;
    el.scrollBy({ left: delta, behavior: 'smooth' });
  }

  protected onTabsWheel(event: WheelEvent): void {
    const el = event.currentTarget as HTMLElement | null;
    if (!el) return;
    if (el.scrollWidth > el.clientWidth && event.deltaY !== 0) {
      event.preventDefault();
      el.scrollLeft += event.deltaY;
    }
  }

  protected toggleFocusMode(): void {
    this.state.toggleFocusMode();
  }

  protected toggleTreePanel(): void {
    const opening = !this.treePanelOpen();
    if (opening) {
      this.contextPanelExpanded.set(false);
    }
    this.treePanelOpen.set(opening);
  }

  protected toggleContextPanelExpanded(): void {
    const expanded = !this.contextPanelExpanded();
    this.contextPanelExpanded.set(expanded);
    if (expanded) {
      this.contextPanelOpen.set(true);
      this.treePanelOpen.set(false);
    }
  }

  protected goToPrevChapter(): void {
    const prev = this.prevChapter();
    if (prev) this.selectChapter(prev.chapter, prev.part);
  }

  protected goToNextChapter(): void {
    const next = this.nextChapter();
    if (next) this.selectChapter(next.chapter, next.part);
  }

  protected startWorkTitleEdit(): void {
    const work = this.activeWork();
    if (!work) return;
    this.workTitleInlineDraft.set(work.title);
    this.editingWorkTitle.set(true);
    setTimeout(() => {
      const input = this.workTitleInput()?.nativeElement;
      if (input) {
        input.focus();
        input.select();
      }
    }, 0);
  }

  protected cancelWorkTitleEdit(): void {
    this.editingWorkTitle.set(false);
  }

  protected commitWorkTitleEdit(): void {
    if (!this.editingWorkTitle()) return;
    this.editingWorkTitle.set(false);
    const work = this.activeWork();
    if (!work) return;
    const nextTitle = this.workTitleInlineDraft().trim();
    if (!nextTitle || nextTitle === work.title) return;

    this.state.getTechnicalSession().subscribe({
      next: (session) => {
        this.http.patch<Work>(`/api/works/${work.id}`, {
          title: nextTitle,
          synopsis: work.synopsis ?? '',
          genre: work.genre ?? '',
          authors: work.authors ?? [],
          language: work.language || 'pt-BR',
          expectedVersion: work.version,
        }, { headers: { 'X-CSRF-Token': session.csrfToken } }).subscribe({
          next: (updated) => {
            const merged = { ...work, ...updated, title: updated.title || nextTitle };
            this.activeWork.set(merged);
            this.works.update((list) => list.map((w) => (w.id === merged.id ? { ...w, ...merged } : w)));
          },
        });
      },
    });
  }

  protected startChapterTitleEdit(): void {
    const chap = this.selectedChapter();
    if (!chap) return;
    this.chapterTitleDraft.set(chap.title);
    this.editingChapterTitle.set(true);
    setTimeout(() => {
      const input = this.chapterTitleInput()?.nativeElement;
      if (input) {
        input.focus();
        input.select();
      }
    }, 0);
  }

  protected cancelChapterTitleEdit(): void {
    this.editingChapterTitle.set(false);
  }

  protected commitChapterTitleEdit(): void {
    if (!this.editingChapterTitle()) return;
    this.editingChapterTitle.set(false);
    const chap = this.selectedChapter();
    if (!chap) return;
    const nextTitle = this.chapterTitleDraft().trim();
    if (!nextTitle || nextTitle === chap.title) return;

    this.state.getTechnicalSession().subscribe({
      next: (session) => {
        this.http.patch<SectionNode>(`/api/sections/${chap.id}`, {
          title: nextTitle,
          expectedVersion: chap.version,
        }, { headers: { 'X-CSRF-Token': session.csrfToken } }).subscribe({
          next: (updated) => {
            if (this.selectedChapter()?.id === chap.id) {
              this.selectedChapter.set({ ...chap, title: updated.title, version: updated.version });
            }
            this.outline.update((out) => {
              if (!out) return out;
              return {
                ...out,
                parts: out.parts.map((p) => ({
                  ...p,
                  children: (p.children || []).map((c) => (c.id === chap.id ? { ...c, title: updated.title, version: updated.version } : c)),
                })),
                chapters: out.chapters.map((c) => (c.id === chap.id ? { ...c, title: updated.title, version: updated.version } : c)),
              };
            });
          },
        });
      },
    });
  }

  protected openSectionModal(type: 'PART' | 'CHAPTER', parentId: string | null = null): void {
    this.sectionModalType.set(type);
    this.sectionParentId.set(parentId);
    this.sectionTitleDraft.set('');
    this.sectionModalError.set('');
    this.sectionModalOpen.set(true);
  }

  protected closeSectionModal(): void {
    this.sectionModalOpen.set(false);
    this.sectionModalError.set('');
  }

  protected createSection(): void {
    const title = this.sectionTitleDraft().trim();
    const msId = this.manuscriptId();
    if (!title) {
      this.sectionModalError.set('Informe um título.');
      return;
    }
    if (!msId) return;
    const type = this.sectionModalType();
    const parentId = this.sectionParentId();

    this.state.getTechnicalSession().subscribe({
      next: (session) => {
        const headers = { 'X-CSRF-Token': session.csrfToken };
        if (type === 'PART') {
          this.http.post<SectionNode>(`/api/manuscripts/${msId}/parts`, { title }, { headers }).subscribe({
            next: (node) => {
              this.selectedPartId.set(node.id);
              this.closeSectionModal();
              this.fetchOutline(msId, false);
            },
            error: () => this.sectionModalError.set('Não foi possível criar a parte.'),
          });
        } else {
          const payload = parentId ? { title, partId: parentId } : { title };
          this.http.post<SectionNode>(`/api/manuscripts/${msId}/chapters`, payload, { headers }).subscribe({
            next: (node) => {
              this.closeSectionModal();
              this.fetchOutline(msId, false, node.id);
            },
            error: () => this.sectionModalError.set('Não foi possível criar o capítulo.'),
          });
        }
      },
      error: () => this.sectionModalError.set('Sua sessão expirou.'),
    });
  }

  protected runCommand(id: EditorCommandId): void {
    this.editorCommands.find((c) => c.id === id)?.run();
  }

  private editorChain(): any {
    return this.editor?.chain().focus();
  }

  protected isCommandActive(id: EditorCommandId): boolean {
    if (!this.editor) return false;
    if (id === 'bold' || id === 'italic' || id === 'underline' || id === 'bulletList' || id === 'orderedList') return this.editor.isActive(id);
    if (id === 'indentFirstLine') return this.editor.isActive('paragraph') && this.editor.getAttributes('paragraph')['indent'] !== false;
    if (id === 'noIndent') return this.editor.isActive('paragraph') && this.editor.getAttributes('paragraph')['indent'] === false;
    if (id.startsWith('heading')) return this.editor.isActive('heading', { level: Number(id.slice(-1)) });
    return false;
  }

  protected saveNow(): void {
    const chapter = this.selectedChapter();
    if (!chapter) return;
    if (this.autosaveTimer) clearTimeout(this.autosaveTimer);
    this.autosaveTimer = null;
    this.saveStatus.set('Salvando...');
    this.flushAutosave(chapter.id, this.editor?.getText() ?? this.editorText());
  }

  private initializeEditor(host: HTMLElement): void {
    const captureEmDash = (event: KeyboardEvent) => {
      if (!this.editor?.isFocused || !this.isEmDashShortcut(event)) return;
      event.preventDefault();
      event.stopImmediatePropagation();
      this.runCommand('emdash');
    };
    host.addEventListener('keydown', captureEmDash, true);
    this.destroyRef.onDestroy(() => host.removeEventListener('keydown', captureEmDash, true));

    const captureContextMenu = (event: MouseEvent) => {
      const mark = (event.target as HTMLElement | null)?.closest('.review-mark[data-review-id]') as HTMLElement | null;
      if (!mark) return;
      const id = mark.getAttribute('data-review-id');
      const match = this.allMatchesForFilter().find((m) => m.id === id);
      if (!match) return;
      event.preventDefault();
      this.reviewContextMenu.set({ x: event.clientX, y: event.clientY, match });
    };
    host.addEventListener('contextmenu', captureContextMenu);
    this.destroyRef.onDestroy(() => host.removeEventListener('contextmenu', captureContextMenu));

    this.editor = new Editor({
      element: host,
      extensions: [
        StarterKit.configure({ paragraph: false }),
        DocLayoutAttrs,
        OrderedListStyling,
        IndentedParagraph,
        InlineTextStyleMark,
        TextHighlightMark,
        FootnoteNode,
        EditorialBreakNode,
        PaginationExtension,
        ReviewHighlightExtension,
        SourceHighlightExtension,
        Underline,
        TextAlign.configure({ types: ['heading', 'paragraph'] }),
      ],
      content: this.textToDocument(this.editorText()),
      editorProps: {
        attributes: { class: 'ProseMirror', 'aria-label': 'Texto do capítulo' },
        handleKeyDown: (_view, event) => this.handleEditorShortcut(event),
        handleClick: (_view, _pos, event) => {
          const target = (event.target as HTMLElement | null)?.closest('sup[data-footnote-id]') as HTMLElement | null;
          if (!target) return false;
          const id = target.getAttribute('data-footnote-id');
          const match = this.footnotes().find((f) => f.id === id);
          if (match) {
            this.openFootnoteModal(match);
            return true;
          }
          return false;
        },
      },
      onSelectionUpdate: ({ editor }) => {
        this.saveLastParagraphCursor(editor);
      },
      onUpdate: ({ editor }) => {
        this.refreshFootnotes();
        this.saveLastParagraphCursor(editor);
        this.onEditorInput(editor.getText());
      },
    });

    const onHostMouseUp = () => {
      if (!this.formatPainterArmed() || !this.editor) return;
      requestAnimationFrame(() => {
        if (this.formatPainterArmed()) {
          this.applyFormatPainterToSelection(true);
        }
      });
    };
    host.addEventListener('mouseup', onHostMouseUp);
    this.destroyRef.onDestroy(() => host.removeEventListener('mouseup', onHostMouseUp));

    const observer = new ResizeObserver(() => {
      if (this.isPaginating) return;
      const hidden = host.offsetParent === null;
      const width = host.clientWidth;
      if (!hidden && (this.wasHidden || width !== this.lastObservedWidth)) {
        this.wasHidden = false;
        this.lastObservedWidth = width;
        requestAnimationFrame(() => this.updatePageCount());
      } else if (hidden) {
        this.wasHidden = true;
      }
    });
    observer.observe(host);
    this.destroyRef.onDestroy(() => observer.disconnect());
  }

  private handleEditorShortcut(event: KeyboardEvent): boolean {
    if (event.isComposing) return false;
    if (event.key === 'Escape' && (this.caseMenuOpen() || this.textColorMenuOpen() || this.highlightColorMenuOpen() || this.orderedListMenuOpen())) {
      event.preventDefault();
      this.caseMenuOpen.set(false);
      this.textColorMenuOpen.set(false);
      this.highlightColorMenuOpen.set(false);
      this.orderedListMenuOpen.set(false);
      return true;
    }
    if (event.key === 'Escape' && this.formatPainterArmed()) {
      event.preventDefault();
      this.formatPainterArmed.set(false);
      return true;
    }
    if (event.shiftKey && event.key === 'F3' && !event.ctrlKey && !event.altKey && !event.metaKey) {
      event.preventDefault();
      this.changeTextCaseWithShortcut();
      return true;
    }
    if (event.key === 'F7') {
      event.preventDefault();
      this.reviewCurrentChapter();
      return true;
    }
    if (this.isEmDashShortcut(event)) {
      event.preventDefault();
      this.runCommand('emdash');
      return true;
    }
    const modifiedKey = event.key.toLowerCase();
    if (event.ctrlKey && event.altKey && (modifiedKey === 'c' || modifiedKey === 'v')) {
      event.preventDefault();
      if (modifiedKey === 'c') this.copyFormattingShortcut();
      else this.pasteFormattingShortcut();
      return true;
    }
    if (event.getModifierState('AltGraph')) return false;
    if (event.ctrlKey && event.shiftKey && !event.altKey && !event.metaKey && modifiedKey === 'a') {
      event.preventDefault();
      this.transformSelectedText('uppercase');
      return true;
    }
    if (event.ctrlKey && event.altKey && event.key.toLowerCase() === 'f') {
      event.preventDefault();
      this.runCommand('footnote');
      return true;
    }
    if (event.ctrlKey && event.altKey && ['1', '2', '3'].includes(event.key)) {
      event.preventDefault();
      this.runCommand(`heading${event.key}` as EditorCommandId);
      return true;
    }
    if (!event.ctrlKey || event.altKey || event.metaKey) return false;
    if (event.key === 'Enter') {
      event.preventDefault();
      this.runCommand('pageBreak');
      return true;
    }
    const key = event.key.toLowerCase();
    if (key === 'm') {
      event.preventDefault();
      this.runCommand(event.shiftKey ? 'noIndent' : 'indentFirstLine');
      return true;
    }
    if (event.shiftKey && key === 'v') {
      event.preventDefault();
      void this.pastePlainText();
      return true;
    }
    if (event.shiftKey && (key === '8' || event.key === '*')) {
      event.preventDefault();
      this.toggleFormattingMarks();
      return true;
    }
    if (event.shiftKey) return false;
    const bindings: Record<string, EditorCommandId> = {
      n: 'bold', i: 'italic', u: 'underline', s: 'save',
      e: 'alignCenter', j: 'alignJustify', l: 'alignLeft', r: 'alignRight',
      z: 'undo', y: 'redo',
    };
    if (event.code === 'Space') {
      event.preventDefault();
      this.runCommand('clearFormatting');
      return true;
    }
    const command = bindings[key];
    if (command) {
      event.preventDefault();
      this.runCommand(command);
      return true;
    }
    return false;
  }

  private isEmDashShortcut(event: KeyboardEvent): boolean {
    if (event.isComposing) return false;
    const modifiersMatch =
      (event.ctrlKey && event.altKey) ||
      (event.shiftKey && event.altKey) ||
      event.getModifierState('AltGraph');
    const physicalDash =
      ['Minus', 'NumpadSubtract', 'IntlYen'].includes(event.code) ||
      ['-', '¥'].includes(event.key);
    return modifiersMatch && physicalDash;
  }

  private setEditorContentFromJson(content: unknown): void {
    const doc = content && typeof content === 'object' ? content : this.textToDocument('');
    this.editor?.commands.setContent(doc as any, { emitUpdate: false });
    this.refreshFootnotes();
    const text = this.editor?.getText() ?? '';
    this.updateCounts(text);
  }

  private setEditorTextAndCounts(text: string, doc: unknown): void {
    this.editor?.commands.setContent(doc as any, { emitUpdate: false });
    this.refreshFootnotes();
    this.updateCounts(text);
  }

  protected activeLiteraryStyle(): string {
    if (!this.editor) return 'body';
    if (this.editor.isActive('heading', { level: 1 })) return 'heading1';
    if (this.editor.isActive('heading', { level: 2 })) return 'heading2';
    if (this.editor.isActive('heading', { level: 3 })) return 'heading3';
    const attrs = this.editor.getAttributes('paragraph');
    const customId = attrs['customStyleId'] as string | undefined;
    if (customId && this.reusableStyles().some((s) => s.id === customId)) {
      return `custom:${customId}`;
    }
    const style = attrs['literaryStyle'] as LiteraryStyle | undefined;
    if (style && style !== 'body') return style;
    return attrs['indent'] === false ? 'first-paragraph' : 'body';
  }

  protected applyLiteraryStyle(style: string): void {
    if (!this.editor) return;
    if (style.startsWith('custom:')) {
      const id = style.slice(7);
      const found = this.reusableStyles().find((s) => s.id === id);
      if (found) this.applyReusableStyle(found);
      return;
    }
    if (style === 'heading1') { this.runCommand('heading1'); return; }
    if (style === 'heading2') { this.runCommand('heading2'); return; }
    if (style === 'heading3') { this.runCommand('heading3'); return; }
    const indent = style === 'body';
    this.editor.chain().focus().setParagraph().updateAttributes('paragraph', {
      literaryStyle: style,
      indent,
      fontFamily: null,
      fontSizePt: null,
      textColor: null,
      customStyleId: null,
    }).run();
  }

  private refreshFootnotes(): void {
    if (!this.editor) {
      this.footnotes.set([]);
      return;
    }
    const items: FootnoteItem[] = [];
    this.editor.state.doc.descendants((node) => {
      if (node.type.name === 'footnote') {
        items.push({
          id: String(node.attrs['id'] || ''),
          index: items.length + 1,
          text: String(node.attrs['text'] || ''),
        });
      }
    });
    this.footnotes.set(items);
  }

  protected openFootnoteModal(existing?: FootnoteItem): void {
    this.editingFootnoteId.set(existing?.id ?? null);
    this.footnoteDraft.set(existing?.text ?? '');
    this.footnoteError.set('');
    this.footnoteModalOpen.set(true);
  }

  protected closeFootnoteModal(): void {
    this.footnoteModalOpen.set(false);
    this.editingFootnoteId.set(null);
    this.footnoteError.set('');
  }

  protected saveFootnote(): void {
    const text = this.footnoteDraft().trim();
    if (!text) {
      this.footnoteError.set('Informe o texto da nota de rodapé.');
      return;
    }
    if (!this.editor) return;
    const editId = this.editingFootnoteId();
    if (editId) {
      const { tr } = this.editor.state;
      this.editor.state.doc.descendants((node, pos) => {
        if (node.type.name === 'footnote' && node.attrs['id'] === editId) {
          tr.setNodeMarkup(pos, undefined, { ...node.attrs, text });
        }
      });
      this.editor.view.dispatch(tr);
    } else {
      const id = `fn-${Date.now()}-${Math.random().toString(36).slice(2, 6)}`;
      this.editor.chain().focus().insertContent({ type: 'footnote', attrs: { id, text } }).run();
    }
    this.refreshFootnotes();
    this.closeFootnoteModal();
  }

  protected removeFootnote(): void {
    const editId = this.editingFootnoteId();
    if (!this.editor || !editId) return;
    const { tr } = this.editor.state;
    const ranges: Array<{ from: number; to: number }> = [];
    this.editor.state.doc.descendants((node, pos) => {
      if (node.type.name === 'footnote' && node.attrs['id'] === editId) {
        ranges.push({ from: pos, to: pos + node.nodeSize });
      }
    });
    for (const r of ranges.reverse()) {
      tr.delete(r.from, r.to);
    }
    this.editor.view.dispatch(tr);
    this.refreshFootnotes();
    this.closeFootnoteModal();
  }

  private loadPageConfig(workId: string): void {
    try {
      const raw = localStorage.getItem(`bear-lore.page-config.${workId}`);
      if (raw) {
        const parsed = JSON.parse(raw) as PagePreset;
        if (parsed && parsed.widthCm && parsed.heightCm) {
          this.pageConfig.set({
            ...PAGE_PRESETS[0],
            ...parsed,
            headerFooter: { ...DEFAULT_HEADER_FOOTER, ...(parsed.headerFooter ?? {}) },
          });
          return;
        }
      }
    } catch {
      // Fallback to default preset
    }
    this.pageConfig.set({ ...PAGE_PRESETS[0], headerFooter: { ...DEFAULT_HEADER_FOOTER } });
  }

  private loadManuscriptLayoutAndTemplates(manuscriptId: string): void {
    this.layoutService.getManuscriptLayout(manuscriptId).subscribe({
      next: (res) => {
        this.manuscriptDefaultLayout.set(clonePageLayout(res.defaultLayout));
        this.manuscriptChapterOpening.set({ ...DEFAULT_CHAPTER_OPENING, ...res.chapterOpening });
      },
      error: () => {
        this.manuscriptDefaultLayout.set(clonePageLayout(DEFAULT_PAGE_LAYOUT));
        this.manuscriptChapterOpening.set({ ...DEFAULT_CHAPTER_OPENING });
      },
    });
    this.layoutService.listTemplates().subscribe({
      next: (res) => this.editorialTemplates.set(res.items || []),
      error: () => this.editorialTemplates.set([]),
    });
  }

  protected verticalAlignmentLabel(val: VerticalAlignment): string {
    const map: Record<VerticalAlignment, string> = {
      top: 'Superior',
      center: 'Centralizado',
      bottom: 'Inferior',
      justify: 'Justificado',
    };
    return map[val] || 'Superior';
  }

  private currentBasePageLayout(): PageLayout {
    const cfg = this.pageConfig();
    const def = this.manuscriptDefaultLayout();
    return {
      ...clonePageLayout(def),
      pageSize: { widthMm: Math.round(cfg.widthCm * 10), heightMm: Math.round(cfg.heightCm * 10) },
      margins: {
        top: Math.round(cfg.topCm * 10),
        bottom: Math.round(cfg.bottomCm * 10),
        left: Math.round(cfg.innerCm * 10),
        right: Math.round(cfg.outerCm * 10),
        mirrored: cfg.mirrored,
      },
    };
  }

  private resolveSectionAtSelection(): { sectionStartPos: number; firstContentPos: number | null; layout: PageLayout; templateName: string } {
    const base = this.currentBasePageLayout();
    if (!this.editor) {
      return { sectionStartPos: 0, firstContentPos: null, layout: base, templateName: 'Página normal' };
    }
    const selPos = this.editor.state.selection.from;
    const docAttrs = this.editor.state.doc.attrs as { sectionLayout?: PageLayout; templateName?: string };
    let sectionStartPos = 0;
    let layout = docAttrs.sectionLayout ? { ...base, ...docAttrs.sectionLayout } : base;
    let templateName = docAttrs.templateName || 'Página normal';

    this.editor.state.doc.forEach((node, offset) => {
      if (offset < selPos && node.type.name === 'editorialBreak' && node.attrs['breakType'] !== 'page') {
        sectionStartPos = offset;
        const l = node.attrs['layout'] as PageLayout | null;
        layout = l ? { ...base, ...l } : base;
        templateName = (node.attrs['templateName'] as string) || 'Seção personalizada';
      }
    });

    const pages = this.renderedPages();
    const curPage = pages.find((p) => p.pageNumber === this.activePageNumber()) || pages[0];
    return {
      sectionStartPos,
      firstContentPos: curPage?.firstContentPos ?? null,
      layout: curPage?.layout ? clonePageLayout(curPage.layout) : layout,
      templateName: curPage?.templateName || templateName,
    };
  }

  private loadBookTypography(workId: string): void {
    this.ensureGoogleFontsLoaded();
    try {
      const raw = localStorage.getItem(`bear-lore.typography.${workId}`);
      if (raw) {
        this.bookTypography.set({ ...DEFAULT_BOOK_TYPOGRAPHY, ...(JSON.parse(raw) as Partial<TypographyConfig>) });
      } else {
        this.bookTypography.set({ ...DEFAULT_BOOK_TYPOGRAPHY });
      }
      const rawStyles = localStorage.getItem(`bear-lore.custom-styles.${workId}`);
      this.reusableStyles.set(rawStyles ? (JSON.parse(rawStyles) as ReusableParagraphStyle[]) : []);
    } catch {
      this.bookTypography.set({ ...DEFAULT_BOOK_TYPOGRAPHY });
      this.reusableStyles.set([]);
    }
  }

  private ensureGoogleFontsLoaded(): void {
    if (typeof document === 'undefined') return;
    if (document.getElementById('bear-lore-google-fonts')) return;
    const link = document.createElement('link');
    link.id = 'bear-lore-google-fonts';
    link.rel = 'stylesheet';
    link.href = 'https://fonts.googleapis.com/css2?family=EB+Garamond:ital,wght@0,400..700;1,400..700&family=Crimson+Pro:ital,wght@0,400..700;1,400..700&family=Libre+Baskerville:ital,wght@0,400;0,700;1,400&family=Lora:ital,wght@0,400..700;1,400..700&family=Merriweather:ital,wght@0,400;0,700;1,400&family=Source+Serif+4:ital,wght@0,400..700;1,400..700&family=Cormorant+Garamond:ital,wght@0,400;0,600;0,700;1,400&family=Spectral:ital,wght@0,400;0,600;0,700;1,400&family=PT+Serif:ital,wght@0,400;0,700;1,400&family=Inter:wght@400;600;700&display=swap';
    document.head.appendChild(link);
  }

  protected updateTypographyDraft<K extends keyof TypographyConfig>(field: K, value: TypographyConfig[K]): void {
    this.typographyDraft.update((d) => ({ ...d, [field]: value }));
  }

  protected resetBookTypographyToPrintDefault(): void {
    this.typographyDraft.set({ ...DEFAULT_BOOK_TYPOGRAPHY });
  }

  protected createReusableStyle(): void {
    const name = this.newStyleName().trim();
    if (!name) return;
    const d = this.typographyDraft();
    const style: ReusableParagraphStyle = {
      id: `sty-${Date.now()}-${Math.random().toString(36).slice(2, 6)}`,
      name,
      fontFamily: d.fontFamily,
      fontSizePt: d.fontSizePt,
      textColor: d.textColor,
      lineHeight: d.lineHeight,
      firstLineIndentEm: d.firstLineIndentEm,
      paragraphSpacingRem: d.paragraphSpacingRem,
      textAlign: d.defaultTextAlign,
    };
    this.reusableStyles.update((list) => [...list, style]);
    this.newStyleName.set('');
    const id = this.workId();
    if (id) {
      localStorage.setItem(`bear-lore.custom-styles.${id}`, JSON.stringify(this.reusableStyles()));
    }
  }

  protected applyReusableStyle(st: ReusableParagraphStyle): void {
    if (!this.editor) return;
    this.editor.chain().focus().setParagraph().updateAttributes('paragraph', {
      fontFamily: st.fontFamily,
      fontSizePt: st.fontSizePt,
      textColor: st.textColor,
      indent: st.firstLineIndentEm > 0,
      customStyleId: st.id,
      literaryStyle: 'body',
    }).setTextAlign(st.textAlign).run();
    requestAnimationFrame(() => this.updatePageCount());
  }

  protected deleteReusableStyle(styleId: string): void {
    this.reusableStyles.update((list) => list.filter((s) => s.id !== styleId));
    const id = this.workId();
    if (id) {
      localStorage.setItem(`bear-lore.custom-styles.${id}`, JSON.stringify(this.reusableStyles()));
    }
  }

  protected toggleLayoutMenu(event: MouseEvent): void {
    const next = !this.layoutMenuOpen();
    this.closeToolbarMenus();
    if (next && typeof window !== 'undefined') {
      const btn = event.currentTarget as HTMLElement | null;
      if (btn) {
        const rect = btn.getBoundingClientRect();
        const below = window.innerHeight - rect.bottom - 12;
        const above = rect.top - 12;
        const openBelow = below >= 180 || below >= above;
        const maxHeight = Math.max(120, Math.min(340, openBelow ? below : above));
        const top = openBelow ? rect.bottom + 4 : Math.max(8, rect.top - maxHeight - 4);
        this.layoutMenuPos.set({
          left: Math.max(8, Math.min(rect.left, window.innerWidth - 284)),
          top,
          maxHeight,
        });
      }
    }
    this.layoutMenuOpen.set(next);
  }

  protected closeToolbarMenusOnOutsideClick(event: MouseEvent): void {
    const target = event.target;
    if (target instanceof Element && target.closest('.toolbar-group-toggle')) return;
    if (this.compactToolbarGroup() && target instanceof Element && target.closest('.toolbar-group.compact-open')) return;
    if (this.compactToolbarGroup()) {
      this.compactToolbarGroup.set(null);
    }
    if (target instanceof Element && target.closest('.toolbar-palette-menu, .toolbar-case-split, .toolbar-color-split, .clipboard-paste-split, .toolbar-layout-menu-wrap, .review-toolbar-group')) return;
    this.closeToolbarMenus();
  }

  protected toggleCompactToolbarMode(): void {
    this.compactToolbarGroup.set(null);
    this.compactToolbarOverride.set(this.compactToolbarMode() ? 'expanded' : 'compact');
  }

  protected toggleCompactToolbarGroup(group: string, event: MouseEvent): void {
    if (this.compactToolbarGroup() === group) {
      this.compactToolbarGroup.set(null);
      return;
    }
    this.closeToolbarMenus();
    if (typeof window !== 'undefined') {
      const rect = (event.currentTarget as HTMLElement).getBoundingClientRect();
      const maxWidth = Math.min(520, window.innerWidth - 16);
      const maxHeight = Math.min(520, window.innerHeight - 24);
      const below = window.innerHeight - rect.bottom - 12;
      const top = below >= Math.min(maxHeight, 280) ? rect.bottom + 4 : Math.max(8, rect.top - maxHeight - 4);
      this.compactToolbarPosition.set({
        left: Math.max(8, Math.min(rect.left, window.innerWidth - maxWidth - 8)),
        top,
        maxWidth,
        maxHeight: Math.min(maxHeight, window.innerHeight - top - 12),
      });
    }
    this.compactToolbarGroup.set(group);
  }

  private closeToolbarMenus(): void {
    this.layoutMenuOpen.set(false);
    this.reviewMenuOpen.set(false);
    this.caseMenuOpen.set(false);
    this.textColorMenuOpen.set(false);
    this.highlightColorMenuOpen.set(false);
    this.pasteMenuOpen.set(false);
    this.orderedListMenuOpen.set(false);
  }

  protected toggleReviewMenu(): void {
    const next = !this.reviewMenuOpen();
    this.closeToolbarMenus();
    this.reviewMenuOpen.set(next);
  }

  protected toggleToolbarPopup(menu: 'text' | 'highlight' | 'case' | 'paste' | 'orderedList', event: MouseEvent): void {
    const current = menu === 'text' ? this.textColorMenuOpen() : menu === 'highlight' ? this.highlightColorMenuOpen() : menu === 'case' ? this.caseMenuOpen() : menu === 'orderedList' ? this.orderedListMenuOpen() : this.pasteMenuOpen();
    this.textColorMenuOpen.set(false);
    this.highlightColorMenuOpen.set(false);
    this.caseMenuOpen.set(false);
    this.pasteMenuOpen.set(false);
    this.orderedListMenuOpen.set(false);
    if (!current && typeof window !== 'undefined') {
      if (menu === 'orderedList' && this.editor?.isActive('orderedList')) {
        const attrs = this.editor.getAttributes('orderedList');
        const fmt = attrs['listStyleType'];
        const sep = attrs['separator'];
        const start = Number(attrs['start']);
        if (fmt === 'decimal' || fmt === 'lower-alpha' || fmt === 'upper-alpha' || fmt === 'lower-roman' || fmt === 'upper-roman') {
          this.orderedListFormat.set(fmt);
        }
        if (sep === '.' || sep === ')' || sep === '-') {
          this.orderedListSeparator.set(sep);
        }
        if (Number.isFinite(start) && start >= 1) {
          this.orderedListStart.set(Math.floor(start));
        }
      }
      const rect = (event.currentTarget as HTMLElement).getBoundingClientRect();
      const width = menu === 'paste' ? 320 : menu === 'orderedList' ? 248 : 224;
      const wantedHeight = menu === 'case' ? 150 : menu === 'paste' ? 190 : menu === 'orderedList' ? 250 : 240;
      const left = Math.max(8, Math.min(rect.left, window.innerWidth - width - 8));
      const below = window.innerHeight - rect.bottom - 12;
      const top = below >= Math.min(wantedHeight, 190) ? rect.bottom + 4 : Math.max(8, rect.top - Math.min(wantedHeight, window.innerHeight - 24));
      this.toolbarPopupPosition.set({ left, top, maxHeight: Math.min(wantedHeight, window.innerHeight - top - 12) });
      if (menu === 'text') this.textColorMenuOpen.set(true);
      if (menu === 'highlight') this.highlightColorMenuOpen.set(true);
      if (menu === 'case') this.caseMenuOpen.set(true);
      if (menu === 'paste') this.pasteMenuOpen.set(true);
      if (menu === 'orderedList') this.orderedListMenuOpen.set(true);
    }
  }

  protected toggleOrderedListWithOptions(): void {
    this.orderedListMenuOpen.set(false);
    if (!this.editor) return;
    if (this.editor.isActive('orderedList')) {
      this.editor.chain().focus().toggleOrderedList().run();
      return;
    }
    this.editor
      .chain()
      .focus()
      .toggleOrderedList()
      .updateAttributes('orderedList', {
        listStyleType: this.orderedListFormat(),
        separator: this.orderedListSeparator(),
        start: this.orderedListStart(),
      })
      .run();
  }

  protected applyOrderedListOptions(patch: {
    listStyleType?: 'decimal' | 'lower-alpha' | 'upper-alpha' | 'lower-roman' | 'upper-roman';
    separator?: '.' | ')' | '-';
    start?: number;
  }): void {
    if (patch.listStyleType) this.orderedListFormat.set(patch.listStyleType);
    if (patch.separator) this.orderedListSeparator.set(patch.separator);
    if (patch.start !== undefined) {
      this.orderedListStart.set(Math.max(1, Math.floor(patch.start) || 1));
    }
    if (!this.editor) return;
    const attrs = {
      listStyleType: this.orderedListFormat(),
      separator: this.orderedListSeparator(),
      start: this.orderedListStart(),
    };
    if (this.editor.isActive('orderedList')) {
      this.editor.chain().focus().updateAttributes('orderedList', attrs).run();
    } else {
      this.editor.chain().focus().toggleOrderedList().updateAttributes('orderedList', attrs).run();
    }
  }

  protected openPageSettingsModal(tab: 'layout' | 'margins' | 'paragraphs' | 'headers' | 'templates' | 'opening' = 'layout'): void {
    const cfg = this.pageConfig();
    this.pageDraft.set({ ...cfg, headerFooter: { ...DEFAULT_HEADER_FOOTER, ...cfg.headerFooter } });
    this.typographyDraft.set({ ...this.bookTypography() });
    const sec = this.resolveSectionAtSelection();
    this.layoutDraft.set(clonePageLayout(sec.layout));
    this.openingDraft.set({ ...this.manuscriptChapterOpening() });
    this.selectedTemplateIdDraft.set('');
    this.layoutError.set('');
    this.pageSettingsTab.set(tab);
    this.pageSettingsModalOpen.set(true);
  }

  protected updateLayoutDraftField<K extends keyof PageLayout>(field: K, value: PageLayout[K]): void {
    this.layoutDraft.update((d) => ({ ...d, [field]: value }));
  }

  protected updateOpeningDraftField<K extends keyof ChapterOpeningConfig>(field: K, value: ChapterOpeningConfig[K]): void {
    this.openingDraft.update((d) => ({ ...d, [field]: value }));
  }

  protected selectTemplateIntoDraft(templateId: string): void {
    this.selectedTemplateIdDraft.set(templateId);
    const tpl = this.editorialTemplates().find((t) => t.id === templateId);
    if (tpl) {
      this.layoutDraft.set(clonePageLayout(tpl.layout));
    }
  }

  protected selectPagePreset(id: string): void {
    if (id === 'custom') {
      this.pageDraft.update((d) => ({ ...d, id: 'custom' }));
      return;
    }
    const preset = PAGE_PRESETS.find((p) => p.id === id);
    if (preset) {
      this.pageDraft.update((d) => ({ ...preset, headerFooter: { ...d.headerFooter } }));
    }
  }

  protected updateCustomPageField(field: 'widthCm' | 'heightCm' | 'topCm' | 'bottomCm' | 'innerCm' | 'outerCm', rawValue: string): void {
    const parsed = Number(rawValue);
    if (!Number.isFinite(parsed) || parsed <= 0) return;
    this.pageDraft.update((d) => ({ ...d, id: 'custom', [field]: parsed }));
  }

  protected updateCustomMirrored(mirrored: boolean): void {
    this.pageDraft.update((d) => ({ ...d, id: 'custom', mirrored }));
  }

  protected updateHeaderFooterField<K extends keyof HeaderFooterConfig>(field: K, value: HeaderFooterConfig[K]): void {
    this.pageDraft.update((d) => ({
      ...d,
      headerFooter: { ...d.headerFooter, [field]: value },
    }));
  }

  protected readonly toolbarFontSizes = [9, 10, 10.5, 11, 11.5, 12, 13, 14, 16, 18, 20, 24, 28, 36];
  protected readonly toolbarLineHeights = [1.0, 1.15, 1.3, 1.5, 1.75, 2.0];
  protected readonly toolbarParagraphGaps = [0, 3, 6, 8, 10, 12, 18];

  protected activeInlineFontFamily(): string {
    const mark = this.editor?.getAttributes('inlineTextStyle')['fontFamily'] as string | undefined;
    if (mark) return mark;
    const para = this.editor?.getAttributes('paragraph')['fontFamily'] as string | undefined;
    return para || this.bookTypography().fontFamily;
  }

  protected activeInlineFontSizePt(): number {
    const mark = this.editor?.getAttributes('inlineTextStyle')['fontSizePt'] as number | undefined;
    if (typeof mark === 'number' && mark > 0) return mark;
    const para = this.editor?.getAttributes('paragraph')['fontSizePt'] as number | undefined;
    return typeof para === 'number' && para > 0 ? para : this.bookTypography().fontSizePt;
  }

  protected activeInlineColor(): string {
    const raw = (this.editor?.getAttributes('inlineTextStyle')['color'] as string | undefined)
      || (this.editor?.getAttributes('paragraph')['textColor'] as string | undefined)
      || this.bookTypography().textColor;
    if (raw.startsWith('#') && (raw.length === 7 || raw.length === 4)) return raw;
    const rgb = /^rgb\(\s*(\d+),\s*(\d+),\s*(\d+)\s*\)$/i.exec(raw);
    if (rgb) {
      return '#' + [rgb[1], rgb[2], rgb[3]].map((n) => Number(n).toString(16).padStart(2, '0')).join('');
    }
    return '#1e1c20';
  }

  protected activeParagraphLineHeight(): number {
    const lh = this.editor?.getAttributes('paragraph')['lineHeight'] as number | undefined;
    return typeof lh === 'number' && lh > 0 ? lh : this.bookTypography().lineHeight;
  }

  protected activeParagraphGapRem(): number {
    const gapPt = this.editor?.getAttributes('paragraph')['spaceAfterPt'] as number | undefined;
    if (typeof gapPt === 'number') return gapPt;
    const gapRem = this.editor?.getAttributes('paragraph')['spaceAfterRem'] as number | undefined;
    if (typeof gapRem === 'number') return Math.round(gapRem * 12);
    return Math.round(this.bookTypography().paragraphSpacingRem * 12);
  }

  protected activeVerticalAlignment(): VerticalAlignment {
    return this.resolveSectionAtSelection().layout.verticalAlignment;
  }

  protected applyInlineFontFamily(fontFamily: string): void {
    if (!this.editor || !fontFamily) return;
    const current = this.editor.getAttributes('inlineTextStyle');
    this.editor.chain().focus().setMark('inlineTextStyle', { ...current, fontFamily }).run();
  }

  protected applyInlineFontSize(raw: string): void {
    const fontSizePt = Number(raw);
    if (!this.editor || !Number.isFinite(fontSizePt)) return;
    const current = this.editor.getAttributes('inlineTextStyle');
    this.editor.chain().focus().setMark('inlineTextStyle', { ...current, fontSizePt }).run();
  }

  protected applyInlineTextColor(color: string): void {
    if (!this.editor || !color) return;
    const current = this.editor.getAttributes('inlineTextStyle');
    this.editor.chain().focus().setMark('inlineTextStyle', { ...current, color }).run();
  }

  protected applyParagraphLineHeight(raw: string): void {
    const lineHeight = Number(raw);
    if (!this.editor || !Number.isFinite(lineHeight)) return;
    this.editor.chain().focus().updateAttributes('paragraph', { lineHeight }).run();
  }

  protected applyParagraphSpacingGap(raw: string): void {
    const spaceAfterPt = Number(raw);
    if (!this.editor || !Number.isFinite(spaceAfterPt)) return;
    this.editor.chain().focus().updateAttributes('paragraph', { spaceAfterPt, spaceAfterRem: null }).run();
  }

  private saveLastParagraphCursor(editor: Editor): void {
    const workId = this.workId();
    const sectionId = this.selectedChapter()?.id;
    if (!workId || !sectionId || typeof localStorage === 'undefined') return;
    const parent = editor.state.selection.$from.parent;
    const text = parent?.isTextblock ? parent.textContent.replace(/\s+/g, ' ').trim().slice(0, 180) : '';
    if (!text) return;
    try {
      localStorage.setItem(`bear-lore.lastParagraph.${workId}`, JSON.stringify({ sectionId, text }));
    } catch {
      // ignore storage quota errors
    }
  }

  protected toggleFormatPainter(): void {
    if (this.formatPainterArmed()) {
      this.formatPainterArmed.set(false);
      return;
    }
    if (this.captureFormatPainter()) this.formatPainterArmed.set(true);
  }

  private captureFormatPainter(): boolean {
    if (!this.editor) return false;
    const { state } = this.editor;
    const selection = state.selection;
    const probePos = selection.empty ? selection.from : Math.min(selection.from + 1, selection.to);
    const resolvedMarks = state.doc.resolve(probePos).marks();
    const sourceMarks = state.storedMarks || (resolvedMarks.length ? resolvedMarks : selection.$from.marks());
    const formatMarkNames = new Set(['bold', 'italic', 'underline', 'inlineTextStyle', 'textHighlight']);
    const paragraphKeys = ['indent', 'literaryStyle', 'fontFamily', 'fontSizePt', 'textColor', 'customStyleId', 'lineHeight', 'spaceAfterPt', 'spaceAfterRem', 'textAlign'];
    this.formatPainterSnapshot = {
      marks: sourceMarks.filter((mark) => formatMarkNames.has(mark.type.name)).map((mark) => ({ name: mark.type.name, attrs: { ...mark.attrs } })),
      paragraphAttributes: Object.fromEntries(paragraphKeys.filter((key) => key in selection.$from.parent.attrs).map((key) => [key, selection.$from.parent.attrs[key]])),
    };
    return true;
  }

  protected copyFormattingShortcut(): void {
    this.captureFormatPainter();
  }

  protected pasteFormattingShortcut(): void {
    if (!this.formatPainterSnapshot) return;
    this.applyFormatPainterToSelection(true);
  }

  private applyFormatPainterToSelection(allowWordFallback = false): boolean {
    const editor = this.editor;
    const snapshot = this.formatPainterSnapshot;
    if (!editor || !snapshot) return false;

    const { state, view } = editor;
    let { from, to } = state.selection;
    if (state.selection.empty) {
      if (!allowWordFallback) return false;
      const $from = state.selection.$from;
      const parentStart = $from.start();
      const parentText = $from.parent.textContent;
      const offset = $from.parentOffset;
      const wordChar = /[\p{L}\p{N}_'-]/u;
      let start = offset;
      let end = offset;
      while (start > 0 && wordChar.test(parentText[start - 1])) start--;
      while (end < parentText.length && wordChar.test(parentText[end])) end++;
      from = parentStart + start;
      to = parentStart + end;
    }

    const formatMarkNames = ['bold', 'italic', 'underline', 'inlineTextStyle', 'textHighlight'];
    const transaction = state.tr;
    if (to > from) {
      for (const name of formatMarkNames) {
        const markType = state.schema.marks[name];
        if (markType) transaction.removeMark(from, to, markType);
      }
      for (const mark of snapshot.marks) {
        const markType = state.schema.marks[mark.name];
        if (markType) transaction.addMark(from, to, markType.create(mark.attrs));
      }
    }
    if (Object.keys(snapshot.paragraphAttributes).length) {
      transaction.doc.nodesBetween(from, Math.max(from, to), (node, pos) => {
        if (node.isTextblock) transaction.setNodeMarkup(pos, undefined, { ...node.attrs, ...snapshot.paragraphAttributes });
      });
    }
    view.dispatch(transaction.scrollIntoView());
    this.formatPainterArmed.set(false);
    return true;
  }

  protected async copySelection(): Promise<void> {
    const editor = this.editor;
    if (!editor || editor.state.selection.empty) return;
    try {
      await navigator.clipboard.writeText(editor.state.doc.textBetween(editor.state.selection.from, editor.state.selection.to, '\n'));
    } catch {
      this.recoveredDraftNotice.set('Não foi possível acessar a área de transferência. Use Ctrl+C para copiar.');
    }
  }

  protected async cutSelection(): Promise<void> {
    const editor = this.editor;
    if (!editor || editor.state.selection.empty) return;
    try {
      await navigator.clipboard.writeText(editor.state.doc.textBetween(editor.state.selection.from, editor.state.selection.to, '\n'));
      editor.chain().focus().deleteSelection().run();
    } catch {
      this.recoveredDraftNotice.set('Não foi possível recortar. Use Ctrl+X para recortar a seleção.');
    }
  }

  protected setHighlightColor(color: string): void {
    if (!/^#[\da-f]{6}$/i.test(color)) return;
    this.highlightColor.set(color);
  }

  protected isHighlightActive(): boolean {
    return this.editor?.isActive('textHighlight') ?? false;
  }

  protected applyHighlightToSelection(): boolean {
    if (!this.editor) return false;
    this.editor.chain().focus().setMark('textHighlight', { color: this.highlightColor() }).run();
    return true;
  }

  protected applyCurrentTextColor(): void {
    this.textColorMenuOpen.set(false);
    this.applyInlineTextColor(this.activeInlineColor());
  }

  private isSelectionFullyHighlighted(): boolean {
    const editor = this.editor;
    if (!editor) return false;
    const { from, to, empty } = editor.state.selection;
    if (empty) return editor.isActive('textHighlight');
    const markType = editor.state.schema.marks['textHighlight'];
    if (!markType) return false;
    let hasText = false;
    let allHighlighted = true;
    editor.state.doc.nodesBetween(from, to, (node) => {
      if (!allHighlighted) return false;
      if (node.isText) {
        hasText = true;
        if (!markType.isInSet(node.marks)) {
          allHighlighted = false;
          return false;
        }
      }
      return true;
    });
    return hasText && allHighlighted;
  }

  protected applyCurrentHighlight(): void {
    this.highlightColorMenuOpen.set(false);
    if (!this.editor) return;
    if (this.isSelectionFullyHighlighted()) {
      this.editor.chain().focus().unsetMark('textHighlight').run();
      return;
    }
    this.applyHighlightToSelection();
  }

  protected applyTextCase(value: string): void {
    if (value === 'uppercase' || value === 'lowercase' || value === 'title') this.transformSelectedText(value);
  }

  protected changeTextCaseWithShortcut(): void {
    this.caseMenuOpen.set(false);
    const editor = this.editor;
    if (!editor || editor.state.selection.empty) return;
    const { from, to } = editor.state.selection;
    const selected = editor.state.doc.textBetween(from, to, ' ');
    const mode: TextCase = selected === selected.toLocaleUpperCase('pt-BR') ? 'lowercase' : 'uppercase';
    this.transformSelectedText(mode);
  }

  private transformSelectedText(mode: TextCase): void {
    if (!this.editor || this.editor.state.selection.empty) return;
    this.editor.chain().focus().command(({ state, tr }) => {
      const { from, to } = state.selection;
      const replacements: Array<{ from: number; to: number; text: string; marks: any }> = [];
      state.doc.nodesBetween(from, to, (node, pos) => {
        if (!node.isText || !node.text) return;
        const start = Math.max(from, pos);
        const end = Math.min(to, pos + node.nodeSize);
        const selectedText = node.text.slice(start - pos, end - pos);
        if (!selectedText) return;
        let text = selectedText;
        if (mode === 'uppercase') text = selectedText.toLocaleUpperCase('pt-BR');
        else if (mode === 'lowercase') text = selectedText.toLocaleLowerCase('pt-BR');
        else text = selectedText.toLocaleLowerCase('pt-BR').replace(/(^|[\s\-–—])([\p{L}\p{N}])/gu, (_match, prefix, letter) => prefix + letter.toLocaleUpperCase('pt-BR'));
        replacements.push({ from: start, to: end, text, marks: node.marks });
      });
      if (!replacements.length) return false;
      for (const replacement of replacements.reverse()) {
        tr.replaceWith(replacement.from, replacement.to, state.schema.text(replacement.text, replacement.marks));
      }
      return true;
    }).run();
  }

  protected toggleFormattingMarks(): void {
    this.showFormattingMarks.update((v) => !v);
  }

  protected toggleBreakMarkers(): void {
    this.showBreakMarkers.update((v) => !v);
  }

  protected async pastePlainText(): Promise<void> {
    if (!this.editor) return;
    try {
      const text = await navigator.clipboard.readText();
      this.insertClipboardPlainText(text);
    } catch {
      this.recoveredDraftNotice.set('Permita o acesso à área de transferência ou use Ctrl+Shift+V para colar sem formatação.');
    }
  }

  protected async pasteFromClipboard(mode: 'source' | 'merge'): Promise<void> {
    this.closeToolbarMenus();
    if (!this.editor) return;
    try {
      const items = await navigator.clipboard.read();
      const htmlItem = items.find((item) => item.types.includes('text/html'));
      if (htmlItem) {
        const rawHtml = await (await htmlItem.getType('text/html')).text();
        const parsed = new DOMParser().parseFromString(rawHtml, 'text/html');
        parsed.querySelectorAll('script,style,iframe,object,embed,svg,link,meta').forEach((node) => node.remove());
        parsed.body.querySelectorAll('*').forEach((element) => {
          for (const attribute of Array.from(element.attributes)) {
            if (/^on/i.test(attribute.name) || (mode === 'merge' && /^(style|class|id|data-.+|face|size|color|bgcolor|align)$/i.test(attribute.name))) {
              element.removeAttribute(attribute.name);
            }
          }
        });
        const safeHtml = parsed.body.innerHTML;
        if (safeHtml) {
          this.editor.chain().focus().insertContent(safeHtml).run();
          return;
        }
      }

      const textItem = items.find((item) => item.types.includes('text/plain'));
      if (textItem) {
        this.insertClipboardPlainText(await (await textItem.getType('text/plain')).text());
        return;
      }
      await this.pastePlainText();
    } catch {
      await this.pastePlainText();
    }
  }

  private insertClipboardPlainText(text: string): void {
    if (!this.editor || !text) return;
    const normalized = text.replace(/\r\n/g, '\n');
    const lines = normalized.split('\n');
    if (lines.length === 1) {
      this.editor.chain().focus().insertContent({ type: 'text', text: lines[0] }).run();
    } else {
      const nodes = lines.map((line) =>
        line ? { type: 'paragraph', content: [{ type: 'text', text: line }] } : { type: 'paragraph' }
      );
      this.editor.chain().focus().insertContent(nodes).run();
    }
  }

  protected applyVerticalAlignment(align: VerticalAlignment): void {
    const sec = this.resolveSectionAtSelection();
    const nextLayout: PageLayout = { ...sec.layout, verticalAlignment: align };
    this.applyLayoutToScope(nextLayout, 'current-section', sec.templateName);
  }

  protected insertEditorialBreak(breakType: BreakType, layout?: PageLayout, templateId?: string, templateName?: string): void {
    if (!this.editor) return;
    const attrs: Record<string, unknown> = { breakType };
    if (layout) attrs['layout'] = clonePageLayout(layout);
    if (templateId) attrs['templateId'] = templateId;
    if (templateName) attrs['templateName'] = templateName;

    this.editor.chain().focus().insertContent([
      { type: 'editorialBreak', attrs },
      { type: 'paragraph' },
    ]).run();
    requestAnimationFrame(() => this.updatePageCount());
  }

  private applyLayoutToScope(layout: PageLayout, scope: LayoutScope, templateName?: string, templateId?: string): void {
    if (scope === 'manuscript' || scope === 'all-chapters') {
      this.manuscriptDefaultLayout.set(clonePageLayout(layout));
      const msId = this.manuscriptId();
      if (msId) {
        this.state.getTechnicalSession().subscribe({
          next: (session) => {
            this.layoutService.saveManuscriptLayout(msId, { defaultLayout: layout }, session.csrfToken).subscribe();
          },
        });
      }
      if (!this.editor) return;
    }

    if (!this.editor) return;
    const { state } = this.editor;
    const sec = this.resolveSectionAtSelection();
    const tr = state.tr;

    if (scope === 'current-page' && sec.firstContentPos !== null && sec.firstContentPos > 0 && sec.firstContentPos !== sec.sectionStartPos) {
      const breakNode = state.schema.nodes['editorialBreak'].create({
        breakType: 'next-page',
        layout: clonePageLayout(layout),
        templateId: templateId || null,
        templateName: templateName || null,
      });
      tr.insert(sec.firstContentPos, breakNode);
      this.editor.view.dispatch(tr);
    } else if (sec.sectionStartPos > 0) {
      const node = state.doc.nodeAt(sec.sectionStartPos);
      if (node && node.type.name === 'editorialBreak') {
        tr.setNodeMarkup(sec.sectionStartPos, undefined, {
          ...node.attrs,
          layout: clonePageLayout(layout),
          templateId: templateId ?? node.attrs['templateId'],
          templateName: templateName ?? node.attrs['templateName'],
        });
        this.editor.view.dispatch(tr);
      }
    } else {
      tr.setDocAttribute('sectionLayout', clonePageLayout(layout));
      if (templateId !== undefined) tr.setDocAttribute('templateId', templateId);
      if (templateName !== undefined) tr.setDocAttribute('templateName', templateName);
      this.editor.view.dispatch(tr);
    }
    requestAnimationFrame(() => this.updatePageCount());
  }

  protected applyPageSettings(): void {
    const nextPreset: PagePreset = { ...this.pageDraft(), headerFooter: { ...this.pageDraft().headerFooter } };
    const nextLayout: PageLayout = {
      ...clonePageLayout(this.layoutDraft()),
      pageSize: { widthMm: Math.round(nextPreset.widthCm * 10), heightMm: Math.round(nextPreset.heightCm * 10) },
      margins: {
        top: Math.round(nextPreset.topCm * 10),
        bottom: Math.round(nextPreset.bottomCm * 10),
        left: Math.round(nextPreset.innerCm * 10),
        right: Math.round(nextPreset.outerCm * 10),
        mirrored: nextPreset.mirrored,
      },
      headerFooter: { ...nextPreset.headerFooter },
    };
    if (!validateLayoutMargins(nextLayout)) {
      this.layoutError.set('As margens informadas inviabilizam a área útil da página.');
      return;
    }
    this.layoutError.set('');
    this.pageConfig.set(nextPreset);
    const nextTypo = { ...this.typographyDraft() };
    this.bookTypography.set(nextTypo);
    const id = this.workId();
    if (id) {
      localStorage.setItem(`bear-lore.page-config.${id}`, JSON.stringify(nextPreset));
      localStorage.setItem(`bear-lore.typography.${id}`, JSON.stringify(nextTypo));
    }

    const scope = this.layoutScope();
    const tpl = this.editorialTemplates().find((t) => t.id === this.selectedTemplateIdDraft());
    this.applyLayoutToScope(nextLayout, scope, tpl?.name, tpl?.id);

    if (this.pageSettingsTab() === 'opening') {
      const opening = { ...this.openingDraft() };
      const msId = this.manuscriptId();
      const chap = this.selectedChapter();
      if (this.applyOpeningAsWorkDefault() && msId) {
        this.manuscriptChapterOpening.set(opening);
        this.state.getTechnicalSession().subscribe({
          next: (session) => {
            this.layoutService.saveManuscriptLayout(msId, { chapterOpening: opening }, session.csrfToken).subscribe();
          },
        });
      }
      if (chap) {
        this.state.getTechnicalSession().subscribe({
          next: (session) => {
            this.layoutService.saveChapterOpening(chap.id, opening, session.csrfToken).subscribe();
          },
        });
      }
      if (opening.mode === 'title-page' && this.editor) {
        const hasTitleBreak = (() => {
          let found = false;
          this.editor!.state.doc.descendants((n) => {
            if (n.type.name === 'editorialBreak' && n.attrs['templateId'] === 'sys-chapter-title') found = true;
          });
          return found;
        })();
        if (!hasTitleBreak) {
          this.editor.chain().focus().setTextSelection(1).insertContent([
            { type: 'heading', attrs: { level: 1, textAlign: 'center' }, content: [{ type: 'text', text: chap?.title || 'Capítulo' }] },
            ...(opening.showOrnament ? [{ type: 'paragraph', attrs: { textAlign: 'center' }, content: [{ type: 'text', text: '⁕   ⁕   ⁕' }] }] : []),
            {
              type: 'editorialBreak',
              attrs: {
                breakType: opening.startOnOddPage ? 'odd-page' : 'next-page',
                templateId: 'sys-chapter-title',
                templateName: 'Título de capítulo',
                layout: { ...nextLayout, verticalAlignment: 'top', pageNumberVisible: true },
              },
            },
          ]).run();
        }
      }
    }

    this.pageSettingsModalOpen.set(false);
    requestAnimationFrame(() => this.updatePageCount());
  }

  protected saveCurrentAsTemplate(): void {
    const name = this.customTemplateName().trim();
    if (!name) {
      this.layoutError.set('Informe um nome para o modelo.');
      return;
    }
    const layout = clonePageLayout(this.layoutDraft());
    if (!validateLayoutMargins(layout)) {
      this.layoutError.set('As margens atuais são inválidas para salvar o modelo.');
      return;
    }
    this.layoutError.set('');
    this.state.getTechnicalSession().subscribe({
      next: (session) => {
        this.layoutService.createTemplate({
          name,
          category: 'custom',
          workId: this.workId() || undefined,
          layout,
          defaultAlignment: 'justify',
        }, session.csrfToken).subscribe({
          next: (created) => {
            this.editorialTemplates.update((list) => [created, ...list]);
            this.customTemplateName.set('');
          },
        });
      },
    });
  }

  protected applyTemplateDirectly(tpl: EditorialTemplate): void {
    this.layoutDraft.set(clonePageLayout(tpl.layout));
    this.selectedTemplateIdDraft.set(tpl.id);
    this.applyLayoutToScope(tpl.layout, this.layoutScope(), tpl.name, tpl.id);
    if (this.editor && tpl.defaultAlignment) {
      this.editor.chain().focus().setTextAlign(tpl.defaultAlignment).run();
    }
    this.pageSettingsModalOpen.set(false);
  }

  protected duplicateTemplate(tpl: EditorialTemplate): void {
    this.state.getTechnicalSession().subscribe({
      next: (session) => {
        this.layoutService.createTemplate({
          name: `${tpl.name} (cópia)`,
          category: 'custom',
          workId: this.workId() || undefined,
          layout: clonePageLayout(tpl.layout),
          defaultAlignment: tpl.defaultAlignment,
        }, session.csrfToken).subscribe({
          next: (created) => this.editorialTemplates.update((list) => [created, ...list]),
        });
      },
    });
  }

  protected deleteCustomTemplate(templateId: string): void {
    this.state.getTechnicalSession().subscribe({
      next: (session) => {
        this.layoutService.deleteTemplate(templateId, session.csrfToken).subscribe({
          next: () => {
            this.editorialTemplates.update((list) => list.filter((t) => t.id !== templateId));
          },
        });
      },
    });
  }

  protected openExportModal(): void {
    const chs = this.orderedChapters();
    this.exportScopeMode.set('all');
    this.exportRangeFrom.set(1);
    this.exportRangeTo.set(Math.max(1, chs.length));
    this.exportSelectedIds.set(chs.map((c) => c.chapter.id));
    this.exportModalOpen.set(true);
  }

  protected toggleExportChapter(id: string): void {
    this.exportSelectedIds.update((list) =>
      list.includes(id) ? list.filter((x) => x !== id) : [...list, id]
    );
  }

  protected selectAllExportChapters(selectAll: boolean): void {
    this.exportSelectedIds.set(selectAll ? this.orderedChapters().map((c) => c.chapter.id) : []);
  }

  private resolveExportSectionIds(): string[] | undefined {
    const mode = this.exportScopeMode();
    if (mode === 'all') return undefined;
    const chs = this.orderedChapters();
    if (mode === 'range') {
      const from = Math.max(1, Math.min(chs.length, this.exportRangeFrom()));
      const to = Math.max(1, Math.min(chs.length, this.exportRangeTo()));
      const lo = Math.min(from, to);
      const hi = Math.max(from, to);
      return chs.slice(lo - 1, hi).map((c) => c.chapter.id);
    }
    return this.exportSelectedIds();
  }

  protected confirmExport(): void {
    this.downloadExport(this.exportFormatDraft(), this.resolveExportSectionIds(), this.exportScopeMode());
  }

  protected downloadExport(format: 'docx' | 'pdf' | 'epub' | 'markdown', sectionIds?: string[], exportScope?: string): void {
    const msId = this.manuscriptId();
    if (!msId || this.exporting()) return;
    this.exporting.set(true);
    this.state.getTechnicalSession().subscribe({
      next: (session) => {
        this.layoutService.exportManuscript(format, msId, session.csrfToken, sectionIds, exportScope).subscribe({
          next: (res) => {
            this.exporting.set(false);
            this.exportModalOpen.set(false);
            let blob: Blob;
            let ext: string = format;
            if (format === 'markdown') {
              ext = 'md';
              blob = new Blob([res.content || ''], { type: 'text/markdown;charset=utf-8' });
            } else {
              const bin = atob(res.contentBase64 || '');
              const bytes = new Uint8Array(bin.length);
              for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
              const mimeMap: Record<string, string> = {
                docx: 'application/vnd.openxmlformats-officedocument.wordprocessingml.document',
                pdf: 'application/pdf',
                epub: 'application/epub+zip',
              };
              blob = new Blob([bytes], { type: mimeMap[format] || 'application/octet-stream' });
            }
            const url = URL.createObjectURL(blob);
            const a = document.createElement('a');
            a.href = url;
            a.download = `${(this.activeWork()?.title || 'manuscrito').toLowerCase().replace(/\s+/g, '-')}.${ext}`;
            a.click();
            URL.revokeObjectURL(url);
          },
          error: () => this.exporting.set(false),
        });
      },
      error: () => this.exporting.set(false),
    });
  }

  protected resolveHeaderJustify(pageNum: number): string {
    const align = this.pageConfig().headerFooter.headerAlign || 'center';
    if (align === 'left') return 'flex-start';
    if (align === 'right') return 'flex-end';
    if (align === 'mirrored') return pageNum % 2 === 0 ? 'flex-start' : 'flex-end';
    return 'center';
  }

  protected previewPageNum(): number {
    const p = this.hfPreviewPage();
    if (p === 'first') return 1;
    if (p === 'even') return 2;
    return 3;
  }

  protected activeHfAlign(): string {
    const hf = this.pageDraft().headerFooter;
    return this.hfPreviewTarget() === 'footer' ? (hf.footerAlign || 'center') : (hf.headerAlign || 'center');
  }

  protected setActiveHfAlign(align: string): void {
    const key = this.hfPreviewTarget() === 'footer' ? 'footerAlign' : 'headerAlign';
    this.updateHeaderFooterField(key, align as HeaderFooterConfig['headerAlign']);
  }

  protected activeHfFontFamily(): string {
    const hf = this.pageDraft().headerFooter;
    return this.hfPreviewTarget() === 'footer' ? (hf.footerFontFamily || '') : (hf.headerFontFamily || '');
  }

  protected activeHfFontSizePt(): number {
    const hf = this.pageDraft().headerFooter;
    return this.hfPreviewTarget() === 'footer' ? (hf.footerFontSizePt || 9) : (hf.headerFontSizePt || 9);
  }

  protected activeHfColor(): string {
    const hf = this.pageDraft().headerFooter;
    return this.hfPreviewTarget() === 'footer' ? (hf.footerColor || '#666666') : (hf.headerColor || '#666666');
  }

  protected activeHfBool(suffix: 'Bold' | 'Italic' | 'Underline' | 'Uppercase'): boolean {
    const hf = this.pageDraft().headerFooter as unknown as Record<string, unknown>;
    const prefix = this.hfPreviewTarget() === 'footer' ? 'footer' : 'header';
    return Boolean(hf[prefix + suffix]);
  }

  protected setActiveHfField(suffix: 'FontFamily' | 'FontSizePt' | 'Color' | 'Bold' | 'Italic' | 'Underline' | 'Uppercase', value: unknown): void {
    const prefix = this.hfPreviewTarget() === 'footer' ? 'footer' : 'header';
    this.updateHeaderFooterField((prefix + suffix) as keyof HeaderFooterConfig, value as never);
  }

  protected resolvePreviewTextAlign(align: string, pageNum = 3): string {
    if (align === 'left') return 'left';
    if (align === 'right') return 'right';
    if (align === 'mirrored') return pageNum % 2 === 0 ? 'left' : 'right';
    return 'center';
  }

  protected headerTemplateValue(): string {
    const hf = this.pageDraft().headerFooter;
    const page = this.hfPreviewPage();
    let slot = hf.oddHeader;
    let custom = hf.oddHeaderCustom;
    if (page === 'first' && hf.differentFirstPage) {
      slot = hf.firstPageHeader;
      custom = hf.firstPageHeaderCustom;
    } else if (page === 'even' && hf.differentOddEven) {
      slot = hf.evenHeader;
      custom = hf.evenHeaderCustom;
    }
    switch (slot) {
      case 'custom': return custom || '';
      case 'workTitle': return '{obra}';
      case 'author': return '{autor}';
      case 'chapterTitle': return '{capitulo}';
      case 'pageNumber': return '{pagina}';
      default: return '';
    }
  }

  protected footerTemplateValue(): string {
    const hf = this.pageDraft().headerFooter;
    const page = this.hfPreviewPage();
    let slot = hf.footerContent || 'none';
    let custom = hf.footerCustom;
    if (page === 'first' && hf.differentFirstPage) {
      slot = hf.firstPageFooter || 'none';
      custom = hf.firstPageFooterCustom;
    } else if (page === 'even' && hf.differentOddEven) {
      slot = hf.evenFooter || 'none';
      custom = hf.evenFooterCustom;
    }
    switch (slot) {
      case 'custom': return custom || '';
      case 'workTitle': return '{obra}';
      case 'author': return '{autor}';
      case 'chapterTitle': return '{capitulo}';
      case 'pageNumber': return '{pagina}';
      default: return '';
    }
  }

  protected setHeaderTemplate(value: string): void {
    const hf = this.pageDraft().headerFooter;
    const page = this.hfPreviewPage();
    if (page === 'first' && hf.differentFirstPage) {
      this.updateHeaderFooterField('firstPageHeader', 'custom');
      this.updateHeaderFooterField('firstPageHeaderCustom', value);
    } else if (page === 'even' && hf.differentOddEven) {
      this.updateHeaderFooterField('evenHeader', 'custom');
      this.updateHeaderFooterField('evenHeaderCustom', value);
    } else {
      this.updateHeaderFooterField('oddHeader', 'custom');
      this.updateHeaderFooterField('oddHeaderCustom', value);
    }
  }

  protected setFooterTemplate(value: string): void {
    const hf = this.pageDraft().headerFooter;
    const page = this.hfPreviewPage();
    if (page === 'first' && hf.differentFirstPage) {
      this.updateHeaderFooterField('firstPageFooter', 'custom');
      this.updateHeaderFooterField('firstPageFooterCustom', value);
    } else if (page === 'even' && hf.differentOddEven) {
      this.updateHeaderFooterField('evenFooter', 'custom');
      this.updateHeaderFooterField('evenFooterCustom', value);
    } else {
      this.updateHeaderFooterField('footerContent', 'custom');
      this.updateHeaderFooterField('footerCustom', value);
    }
  }

  protected insertHfVariable(token: string): void {
    if (this.hfPreviewTarget() === 'footer') {
      const cur = this.footerTemplateValue();
      const sep = cur && !cur.endsWith(' ') ? ' ' : '';
      this.setFooterTemplate(`${cur}${sep}${token}`);
    } else {
      const cur = this.headerTemplateValue();
      const sep = cur && !cur.endsWith(' ') ? ' ' : '';
      this.setHeaderTemplate(`${cur}${sep}${token}`);
    }
  }

  protected resolveFooterJustify(pageNum: number): string {
    const align = this.pageConfig().headerFooter.footerAlign || 'center';
    return this.resolvePreviewJustify(align, pageNum);
  }

  protected resolvePreviewJustify(align: string, pageNum = 3): string {
    if (align === 'left') return 'flex-start';
    if (align === 'right') return 'flex-end';
    if (align === 'mirrored') return pageNum % 2 === 0 ? 'flex-start' : 'flex-end';
    return 'center';
  }

  protected resolveDraftHeaderPreviewText(): string {
    const hf = this.pageDraft().headerFooter;
    const pageNum = this.previewPageNum();
    let slot = hf.oddHeader;
    let custom = hf.oddHeaderCustom;
    if (this.hfPreviewPage() === 'first' && hf.differentFirstPage) {
      slot = hf.firstPageHeader;
      custom = hf.firstPageHeaderCustom;
    } else if (this.hfPreviewPage() === 'even' && hf.differentOddEven) {
      slot = hf.evenHeader;
      custom = hf.evenHeaderCustom;
    }
    const base = this.resolveRunningSlot(slot, pageNum, custom);
    if (hf.pageNumberPosition === 'header' && slot !== 'pageNumber' && !(pageNum === 1 && hf.differentFirstPage && !hf.showPageNumberOnFirstPage)) {
      const num = `${hf.pageNumberPrefix}${pageNum}${hf.pageNumberSuffix}`;
      return base ? `${base}  •  ${num}` : num;
    }
    return base;
  }

  protected resolveDraftFooterPreviewText(): string {
    const hf = this.pageDraft().headerFooter;
    const pageNum = this.previewPageNum();
    let slot: RunningSlotContent = hf.footerContent || 'none';
    let custom = hf.footerCustom;
    if (this.hfPreviewPage() === 'first' && hf.differentFirstPage) {
      slot = hf.firstPageFooter || 'none';
      custom = hf.firstPageFooterCustom;
    } else if (this.hfPreviewPage() === 'even' && hf.differentOddEven) {
      slot = hf.evenFooter || 'none';
      custom = hf.evenFooterCustom;
    }
    const base = this.resolveRunningSlot(slot, pageNum, custom);
    if (hf.pageNumberPosition === 'footer' && slot !== 'pageNumber' && !(pageNum === 1 && hf.differentFirstPage && !hf.showPageNumberOnFirstPage)) {
      const num = `${hf.pageNumberPrefix}${pageNum}${hf.pageNumberSuffix}`;
      return base ? `${base}  •  ${num}` : num;
    }
    return base;
  }

  private resolveRunningSlot(slot: RunningSlotContent, pageNum: number, customText?: string): string {
    const workTitle = this.activeWork()?.title || 'Título da obra';
    const authors = this.activeWork()?.authors?.join(', ') || 'Autor';
    const chapterTitle = this.selectedChapter()?.title || 'Capítulo 1';
    switch (slot) {
      case 'workTitle':
        return workTitle;
      case 'author':
        return authors;
      case 'chapterTitle':
        return chapterTitle;
      case 'pageNumber':
        return String(pageNum);
      case 'custom':
        return (customText || '')
          .replace(/\{obra\}/g, workTitle)
          .replace(/\{autor\}/g, authors)
          .replace(/\{capitulo\}/g, chapterTitle)
          .replace(/\{pagina\}/g, String(pageNum))
          .trim();
      default:
        return '';
    }
  }

  protected resolveHeaderText(pageNum: number, layout?: PageLayout, chapterPageIdx?: number): string {
    if (layout && !layout.headerVisible) return '';
    const hf = this.pageConfig().headerFooter;
    const isFirstOfChapter = (chapterPageIdx ?? pageNum) === 1;
    let slot: RunningSlotContent;
    let customText: string | undefined;
    if (isFirstOfChapter && hf.differentFirstPage) {
      slot = hf.firstPageHeader;
      customText = hf.firstPageHeaderCustom;
    } else if (hf.differentOddEven && pageNum % 2 === 0) {
      slot = hf.evenHeader;
      customText = hf.evenHeaderCustom;
    } else {
      slot = hf.oddHeader;
      customText = hf.oddHeaderCustom;
    }
    const base = this.resolveRunningSlot(slot, pageNum, customText);
    const hideFirstNum = isFirstOfChapter && hf.differentFirstPage && !hf.showPageNumberOnFirstPage;
    const showNum = (layout ? layout.pageNumberVisible : true) && !hideFirstNum;
    if (hf.pageNumberPosition === 'header' && slot !== 'pageNumber' && showNum) {
      const num = `${hf.pageNumberPrefix}${pageNum}${hf.pageNumberSuffix}`;
      return base ? `${base}  •  ${num}` : num;
    }
    return base;
  }

  protected resolveFooterText(pageNum: number, layout?: PageLayout, chapterPageIdx?: number): string {
    const hf = this.pageConfig().headerFooter;
    if (layout && !layout.footerVisible && !layout.pageNumberVisible) return '';
    const isFirstOfChapter = (chapterPageIdx ?? pageNum) === 1;
    let slot: RunningSlotContent = hf.footerContent || 'none';
    let custom = hf.footerCustom;
    if (isFirstOfChapter && hf.differentFirstPage && hf.firstPageFooter) {
      slot = hf.firstPageFooter;
      custom = hf.firstPageFooterCustom;
    } else if (hf.differentOddEven && pageNum % 2 === 0 && hf.evenFooter) {
      slot = hf.evenFooter;
      custom = hf.evenFooterCustom;
    }
    const base = (!layout || layout.footerVisible) ? this.resolveRunningSlot(slot, pageNum, custom) : '';
    const hideFirstNum = isFirstOfChapter && hf.differentFirstPage && !hf.showPageNumberOnFirstPage;
    const showNum = (!layout || layout.pageNumberVisible) && !hideFirstNum && hf.pageNumberPosition === 'footer' && slot !== 'pageNumber';
    if (showNum) {
      const num = `${hf.pageNumberPrefix}${pageNum}${hf.pageNumberSuffix}`;
      return base ? `${base}  •  ${num}` : num;
    }
    return base;
  }

  private updateCounts(text: string): void {
    this.editorText.set(text);
    const normalized = text.trim();
    this.wordCount.set(normalized ? normalized.split(/\s+/).length : 0);
    this.characterCount.set(text.length);
    requestAnimationFrame(() => this.updatePageCount());
  }

  private updatePageCount(): void {
    const host = this.editorHost()?.nativeElement;
    const paper = this.paperHost()?.nativeElement;
    if (!this.editor || !host || !paper || host.offsetParent === null || this.isPaginating) {
      if (!this.editor || !host || host.offsetParent === null) {
        this.pageCount.set(1);
      }
      return;
    }

    this.isPaginating = true;
    try {
      const view = this.editor.view;
      const existing = paginationPluginKey.getState(view.state);
      if (existing && existing !== DecorationSet.empty) {
        view.dispatch(view.state.tr.setMeta(paginationPluginKey, DecorationSet.empty));
      }

      const { decos, pages } = this.computePageDecorations(view, paper);
      if (decos.length > 0) {
        view.dispatch(view.state.tr.setMeta(paginationPluginKey, DecorationSet.create(view.state.doc, decos)));
      }
      this.pageCount.set(pages);
    } finally {
      this.isPaginating = false;
    }
  }

  private computePageDecorations(view: EditorView, paper: HTMLElement): { decos: Decoration[]; pages: number } {
    const baseLayout = this.currentBasePageLayout();
    const zoomScale = (this.zoomPercent() || 100) / 100;
    const pxPerCm = 37.7952755906;
    const gapPx = 0.6 * pxPerCm;
    const paperTop = paper.getBoundingClientRect().top;
    const normY = (clientY: number) => (clientY - paperTop) / zoomScale;

    const makeSpacer = (heightPx: number): HTMLElement => {
      const el = document.createElement('span');
      el.className = 'pm-page-spacer';
      el.style.height = `${Math.max(0, heightPx)}px`;
      el.setAttribute('aria-hidden', 'true');
      return el;
    };

    const docAttrs = view.state.doc.attrs as { sectionLayout?: PageLayout; templateName?: string };
    let currentLayout: PageLayout = docAttrs.sectionLayout ? { ...baseLayout, ...docAttrs.sectionLayout } : clonePageLayout(baseLayout);
    let currentTemplateName = docAttrs.templateName || 'Página normal';
    let currentSectionStartPos = 0;

    const dimsFor = (l: PageLayout, physicalPage: number) => {
      let wCm = (l.pageSize?.widthMm || 140) / 10;
      let hCm = (l.pageSize?.heightMm || 210) / 10;
      if (l.orientation === 'landscape' && wCm < hCm) {
        [wCm, hCm] = [hCm, wCm];
      }
      const topCm = (l.margins?.top ?? 20) / 10;
      const bottomCm = (l.margins?.bottom ?? 20) / 10;
      const rawLeft = (l.margins?.left ?? 20) / 10;
      const rawRight = (l.margins?.right ?? 18) / 10;
      const isEven = physicalPage % 2 === 0;
      const leftCm = l.margins?.mirrored && isEven ? rawRight : rawLeft;
      const rightCm = l.margins?.mirrored && isEven ? rawLeft : rawRight;
      return {
        wCm, hCm, topCm, bottomCm, leftCm, rightCm,
        pageH: hCm * pxPerCm,
        topPx: topCm * pxPerCm,
        bottomPx: bottomCm * pxPerCm,
      };
    };

    const pageTopOffsetPx = (pagesList: RenderedPageInfo[]): number => {
      let total = 0;
      for (const pg of pagesList) {
        total += pg.heightCm * pxPerCm + gapPx;
      }
      return total;
    };

    const pagesInfo: RenderedPageInfo[] = [];
    const pushPageInfo = (physicalPage: number, logicalNum: number, layout: PageLayout, tplName: string, isBlankParity: boolean, secStartPos: number, firstContentPos: number | null) => {
      const d = dimsFor(layout, physicalPage);
      const topPxAcc = pageTopOffsetPx(pagesInfo);
      pagesInfo.push({
        pageNumber: physicalPage,
        logicalNumber: logicalNum,
        topCss: `${(topPxAcc / pxPerCm).toFixed(3)}cm`,
        widthCm: d.wCm,
        heightCm: d.hCm,
        topCm: d.topCm,
        bottomCm: d.bottomCm,
        leftCm: d.leftCm,
        rightCm: d.rightCm,
        layout: clonePageLayout(layout),
        templateName: tplName,
        isBlankParity,
        sectionStartPos: secStartPos,
        firstContentPos,
      });
    };

    const decos: Decoration[] = [];
    let currentPage = 1;
    const prevOffset = this.previousChaptersPageOffset();
    let logicalNum = currentLayout.restartPageNumbering ? (currentLayout.startPageNumber || 1) : (1 + prevOffset);
    let accumulatedShift = 0;
    let curPageBlocks: Array<{ pos: number; top: number; bottom: number }> = [];
    let curPageFirstPos: number | null = null;
    let curPageStartY = 0;

    const currentDims = () => dimsFor(currentLayout, currentPage);
    const contentTopOfCurrent = () => curPageStartY + currentDims().topPx;
    const contentBottomOfCurrent = () => curPageStartY + currentDims().pageH - currentDims().bottomPx;

    const finalizeCurrentPage = () => {
      const d = currentDims();
      const usableH = d.pageH - d.topPx - d.bottomPx;
      if (curPageBlocks.length > 0) {
        const first = curPageBlocks[0];
        const last = curPageBlocks[curPageBlocks.length - 1];
        const contentH = Math.max(0, last.bottom - first.top);
        if (contentH < usableH) {
          if (currentLayout.verticalAlignment === 'center') {
            const vShift = (usableH - contentH) / 2;
            if (vShift > 1) {
              decos.push(Decoration.widget(first.pos, () => makeSpacer(vShift), { side: -1 }));
              accumulatedShift += vShift;
            }
          } else if (currentLayout.verticalAlignment === 'bottom') {
            const vShift = usableH - contentH;
            if (vShift > 1) {
              decos.push(Decoration.widget(first.pos, () => makeSpacer(vShift), { side: -1 }));
              accumulatedShift += vShift;
            }
          } else if (currentLayout.verticalAlignment === 'justify' && curPageBlocks.length > 1) {
            const perGap = (usableH - contentH) / (curPageBlocks.length - 1);
            if (perGap > 1) {
              for (let b = 1; b < curPageBlocks.length; b++) {
                decos.push(Decoration.widget(curPageBlocks[b].pos, () => makeSpacer(perGap), { side: -1 }));
              }
              accumulatedShift += perGap * (curPageBlocks.length - 1);
            }
          }
        }
      }
      pushPageInfo(currentPage, logicalNum, currentLayout, currentTemplateName, false, currentSectionStartPos, curPageFirstPos);
      curPageBlocks = [];
      curPageFirstPos = null;
      curPageStartY = pageTopOffsetPx(pagesInfo);
    };

    const advanceToNextPage = () => {
      finalizeCurrentPage();
      currentPage += 1;
      logicalNum += 1;
    };

    const selFrom = view.state.selection.from;
    let activePage = 1;

    view.state.doc.forEach((node, offset) => {
      const dom = view.nodeDOM(offset) as HTMLElement | null;
      if (!dom) return;

      if (offset <= selFrom) {
        activePage = currentPage;
      }

      if (node.type.name === 'editorialBreak') {
        const bt = (node.attrs['breakType'] as BreakType) || 'page';
        const nextLayout = node.attrs['layout'] ? { ...baseLayout, ...(node.attrs['layout'] as PageLayout) } : clonePageLayout(currentLayout);
        const nextTpl = (node.attrs['templateName'] as string) || (bt === 'page' ? currentTemplateName : 'Seção personalizada');

        if (bt === 'continuous') {
          currentLayout = nextLayout;
          currentTemplateName = nextTpl;
          currentSectionStartPos = offset;
          return;
        }

        advanceToNextPage();
        if ((bt === 'odd-page' && currentPage % 2 === 0) || (bt === 'even-page' && currentPage % 2 === 1)) {
          pushPageInfo(currentPage, logicalNum, currentLayout, 'Página em branco', true, currentSectionStartPos, null);
          curPageStartY = pageTopOffsetPx(pagesInfo);
          currentPage += 1;
          logicalNum += 1;
        }
        currentLayout = nextLayout;
        currentTemplateName = nextTpl;
        currentSectionStartPos = offset;
        if (currentLayout.restartPageNumbering) {
          logicalNum = currentLayout.startPageNumber || 1;
        }

        const rect = dom.getBoundingClientRect();
        const realTop = normY(rect.top) + accumulatedShift;
        const shift = Math.max(0, contentTopOfCurrent() - realTop);
        if (shift > 0) {
          decos.push(Decoration.widget(offset + node.nodeSize, () => makeSpacer(shift), { side: -1 }));
          accumulatedShift += shift;
        }
        return;
      }

      if (node.type.name === 'horizontalRule') {
        const rect = dom.getBoundingClientRect();
        const realTop = normY(rect.top) + accumulatedShift;
        if (realTop >= contentTopOfCurrent()) {
          advanceToNextPage();
        }
        const shift = Math.max(0, contentTopOfCurrent() - realTop);
        if (shift > 0) {
          decos.push(Decoration.widget(offset, () => makeSpacer(shift), { side: -1 }));
          accumulatedShift += shift;
        }
        return;
      }

      const range = document.createRange();
      range.selectNodeContents(dom);
      const rawRects = Array.from(range.getClientRects()).filter((r) => r.height > 0 && r.width >= 0);
      if (rawRects.length === 0) {
        const rect = dom.getBoundingClientRect();
        const realTop = normY(rect.top) + accumulatedShift;
        const realBottom = normY(rect.bottom) + accumulatedShift;
        if (realBottom > contentBottomOfCurrent()) {
          advanceToNextPage();
          const shift = Math.max(0, contentTopOfCurrent() - realTop);
          if (shift > 0) {
            decos.push(Decoration.widget(offset, () => makeSpacer(shift), { side: -1 }));
            accumulatedShift += shift;
          }
          if (curPageFirstPos === null) curPageFirstPos = offset;
          curPageBlocks.push({ pos: offset, top: realTop + shift, bottom: realBottom + shift });
        } else {
          if (curPageFirstPos === null) curPageFirstPos = offset;
          curPageBlocks.push({ pos: offset, top: realTop, bottom: realBottom });
        }
        return;
      }

      const lines: Array<{ top: number; bottom: number; clientTop: number; clientBottom: number; left: number }> = [];
      for (const r of rawRects) {
        const nTop = normY(r.top);
        const nBottom = normY(r.bottom);
        const prev = lines[lines.length - 1];
        if (prev && Math.abs(nTop - prev.top) < 6) {
          prev.top = Math.min(prev.top, nTop);
          prev.bottom = Math.max(prev.bottom, nBottom);
          prev.clientTop = Math.min(prev.clientTop, r.top);
          prev.clientBottom = Math.max(prev.clientBottom, r.bottom);
          prev.left = Math.min(prev.left, r.left);
        } else {
          lines.push({ top: nTop, bottom: nBottom, clientTop: r.top, clientBottom: r.bottom, left: r.left });
        }
      }

      let blockStartTop: number | null = null;
      let blockEndBottom: number | null = null;
      let blockStartPos = offset;

      for (let i = 0; i < lines.length; i++) {
        const line = lines[i];
        const realTop = line.top + accumulatedShift;
        const realBottom = line.bottom + accumulatedShift;
        if (realBottom > contentBottomOfCurrent()) {
          if (blockStartTop !== null && blockEndBottom !== null) {
            if (curPageFirstPos === null) curPageFirstPos = blockStartPos;
            curPageBlocks.push({ pos: blockStartPos, top: blockStartTop, bottom: blockEndBottom });
          }
          advanceToNextPage();
          const shift = Math.max(0, contentTopOfCurrent() - realTop);
          if (shift > 0) {
            let breakPos: number | null = i === 0 ? offset : null;
            if (breakPos === null) {
              const hit = view.posAtCoords({ left: line.left + 1, top: (line.clientTop + line.clientBottom) / 2 });
              if (hit && hit.pos > offset && hit.pos < offset + node.nodeSize) {
                breakPos = hit.pos;
              }
            }
            if (breakPos !== null) {
              decos.push(Decoration.widget(breakPos, () => makeSpacer(shift), { side: -1 }));
              accumulatedShift += shift;
              blockStartPos = breakPos;
            }
          }
          blockStartTop = realTop + shift;
          blockEndBottom = realBottom + shift;
        } else {
          if (blockStartTop === null) blockStartTop = realTop;
          blockEndBottom = realBottom;
        }
      }

      if (blockStartTop !== null && blockEndBottom !== null) {
        if (curPageFirstPos === null) curPageFirstPos = blockStartPos;
        curPageBlocks.push({ pos: blockStartPos, top: blockStartTop, bottom: blockEndBottom });
      }
    });

    finalizeCurrentPage();
    this.renderedPages.set(pagesInfo);
    const activeInfo = pagesInfo.find((p) => p.pageNumber === activePage);
    this.activePageNumber.set(activeInfo?.logicalNumber ?? (activePage + prevOffset));
    const curChapId = this.selectedChapter()?.id;
    const msId = this.manuscriptId();
    if (curChapId && pagesInfo.length > 0 && this.chapterPageCounts()[curChapId] !== pagesInfo.length) {
      const nextMap = { ...this.chapterPageCounts(), [curChapId]: pagesInfo.length };
      this.chapterPageCounts.set(nextMap);
      if (msId) {
        try {
          localStorage.setItem(`bear-lore:page-counts:${msId}`, JSON.stringify(nextMap));
        } catch { /* ignore */ }
      }
    }
    return { decos, pages: Math.max(1, pagesInfo.length) };
  }

  private textToDocument(text: string): { type: 'doc'; content: Array<{ type: 'paragraph'; content?: Array<{ type: 'text'; text: string }> }> } {
    return {
      type: 'doc',
      content: (text || '').split(/\r?\n/).map((line) => ({
        type: 'paragraph',
        ...(line ? { content: [{ type: 'text', text: line }] } : {}),
      })),
    };
  }

  protected onEditorInput(text: string): void {
    this.reviewDocSeq++;
    this.styleReport.set(null);
    this.styleReviewModel.set('');
    this.stylePatterns.set([]);
    this.chapterMatches.update((matches) => matches.filter((match) => !match.ruleId.startsWith('AI_STYLE:')));
    this.fullReviewJob.update((job) => job ? {
      ...job,
      results: job.results.map((entry) => entry.chapterId === this.selectedChapter()?.id
        ? { ...entry, matches: entry.matches.filter((match) => !match.ruleId.startsWith('AI_STYLE:')) }
        : entry),
    } : null);
    this.updateCounts(text);
    if (this.reviewPrefs().autoReview) {
      this.scheduleAutoReview();
    }
    const subject = this.state.userSubject();
    const chapterId = this.selectedChapter()?.id;
    if (subject && chapterId) {
      void saveLocalDraft(subject, chapterId, text);
    }
    if (!chapterId) return;
    this.saveStatus.set('Rascunho');
    if (this.autosaveEnabled()) this.scheduleChapterAutosave(chapterId, text);
  }

  private scheduleChapterAutosave(chapterId: string, text: string): void {
    if (this.autosaveTimer) clearTimeout(this.autosaveTimer);
    this.autosaveTimer = setTimeout(() => {
      this.autosaveTimer = null;
      if (this.selectedChapter()?.id !== chapterId) return;
      this.saveStatus.set('Salvando...');
      this.flushAutosave(chapterId, text);
    }, 350);
  }

  private flushAutosave(chapterId: string, text: string): void {
    const content = this.editor?.getJSON() ?? this.textToDocument(text);
    const expectedVersion = this.editorVersion();
    const serialized = JSON.stringify(content);
    const chunkSize = 512 * 1024;

    this.state.getTechnicalSession().subscribe({
      next: (session) => {
        this.state.userSubject.set(session.subject || '');
        const onSaved = (res: { version: number }) => {
          this.editorVersion.set(res.version);
          this.saveStatus.set('Pronto');
          this.recoveredDraftNotice.set('');
          if (session.subject) {
            void clearLocalDraft(session.subject, chapterId);
          }
        };
        if (serialized.length <= chunkSize) {
          this.http.put<{ version: number }>(`/api/sections/${chapterId}/content`, { content, expectedVersion }, {
            headers: { 'X-CSRF-Token': session.csrfToken },
          }).subscribe({
            next: onSaved,
            error: () => this.saveStatus.set('Falha ao salvar'),
          });
        } else {
          void this.uploadChunkedSectionContent(chapterId, serialized, chunkSize, expectedVersion, session.csrfToken)
            .then(onSaved)
            .catch(() => this.saveStatus.set('Falha ao salvar'));
        }
      },
      error: () => this.saveStatus.set('Falha ao salvar'),
    });
  }

  private async uploadChunkedSectionContent(
    chapterId: string,
    serialized: string,
    chunkSize: number,
    expectedVersion: number,
    csrfToken: string
  ): Promise<{ version: number }> {
    const totalChunks = Math.ceil(serialized.length / chunkSize);
    const uploadId = `${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;
    const headers = { 'X-CSRF-Token': csrfToken };
    for (let i = 0; i < totalChunks; i++) {
      const data = serialized.slice(i * chunkSize, (i + 1) * chunkSize);
      await new Promise<void>((resolve, reject) => {
        this.http.post(`/api/sections/${chapterId}/content/chunk`, {
          uploadId,
          chunkIndex: i,
          totalChunks,
          data,
        }, { headers }).subscribe({
          next: () => resolve(),
          error: (err) => reject(err),
        });
      });
    }
    return await new Promise<{ version: number }>((resolve, reject) => {
      this.http.post<{ version: number }>(`/api/sections/${chapterId}/content/commit`, {
        uploadId,
        expectedVersion,
      }, { headers }).subscribe({
        next: (res) => resolve(res),
        error: (err) => reject(err),
      });
    });
  }

  protected loadChapterContextualization(sectionId: string): void {
    const workId = this.activeWork()?.id;
    if (!workId) {
      this.chapterContext.set(null);
      return;
    }
    this.contextualizeError.set('');
    this.http.get<{
      status: 'NOT_CONTEXTUALIZED' | 'READY' | 'STALE';
      summary?: string;
      chunkCount?: number;
      chunkTypes?: Record<string, number>;
      entityCount?: number;
      eventCount?: number;
      relationCount?: number;
      entities?: Array<{ entityId?: string; name: string; kind: string; mentions: number; aliases?: string[] }>;
      events?: Array<{ action: string; summary: string; participants: string[]; participantEntityIds?: string[]; certainty: string }>;
      relations?: Array<{ source: string; target: string; kind: string; evidence: string }>;
    }>(`/api/works/${workId}/sections/${sectionId}/contextualization`).subscribe({
      next: (res) => {
        if (this.selectedChapter()?.id !== sectionId) return;
        this.chapterContext.set({
          status: res.status ?? 'NOT_CONTEXTUALIZED',
          summary: res.summary ?? '',
          chunkCount: res.chunkCount ?? 0,
          chunkTypes: res.chunkTypes ?? {},
          entityCount: res.entityCount ?? 0,
          eventCount: res.eventCount ?? 0,
          relationCount: res.relationCount ?? 0,
          entities: Array.isArray(res.entities) ? res.entities : [],
          events: Array.isArray(res.events) ? res.events : [],
          relations: Array.isArray(res.relations) ? res.relations : [],
        });
      },
      error: () => {
        if (this.selectedChapter()?.id !== sectionId) return;
        this.chapterContext.set(null);
      },
    });
  }

  private async runContextualizeJob(workId: string, sectionId: string, force: boolean): Promise<{
    totalChapters: number;
    updatedChapters: number;
    skippedChapters: number;
    status: string;
  }> {
    const session = await new Promise<{ csrfToken: string }>((resolve, reject) => {
      this.state.getTechnicalSession().subscribe({ next: resolve, error: reject });
    });
    const headers = { 'X-CSRF-Token': session.csrfToken };
    const created = await new Promise<{
      id: string;
      status: string;
      totalChapters: number;
    }>((resolve, reject) => {
      this.http.post<{ id: string; status: string; totalChapters: number }>(
        `/api/works/${workId}/contextualize-jobs`,
        { sectionId, force },
        { headers },
      ).subscribe({ next: resolve, error: reject });
    });

    this.contextualizationJobId.set(created.id);
    this.contextualizeCancelRequested.set(false);
    this.contextualizeCanceling.set(false);

    const total = Math.max(1, created.totalChapters || 1);
    this.contextualizeProgress.set({ current: 0, total, label: 'Preparando contextualização...', percent: 0 });

    let lastProcessed = -1;
    while (true) {
      await new Promise((r) => setTimeout(r, 700));
      const job = await new Promise<{
        status: string;
        totalChapters: number;
        processedChapters: number;
        updatedChapters: number;
        skippedChapters: number;
        currentChapterTitle: string;
        errorMessage: string;
      }>((resolve, reject) => {
        this.http.get<{
          status: string;
          totalChapters: number;
          processedChapters: number;
          updatedChapters: number;
          skippedChapters: number;
          currentChapterTitle: string;
          errorMessage: string;
        }>(`/api/works/${workId}/contextualize-jobs/${created.id}`).subscribe({ next: resolve, error: reject });
      });

      const jobTotal = Math.max(1, job.totalChapters || total);
      const pct = Math.min(100, Math.max(0, Math.round((job.processedChapters / jobTotal) * 100)));
      const label = job.currentChapterTitle
        ? force ? 'Reprocessando capítulo...' : 'Atualizando capítulo...'
        : job.status === 'QUEUED'
          ? force ? 'Preparando reprocessamento...' : 'Preparando atualização...'
          : force ? 'Reprocessando conteúdo...' : 'Atualizando conteúdo...';
      this.contextualizeProgress.set({ current: job.processedChapters, total: jobTotal, label, percent: pct });

      if (job.processedChapters !== lastProcessed) {
        lastProcessed = job.processedChapters;
        const cur = this.selectedChapter();
        if (cur && (!sectionId || sectionId === cur.id)) this.loadChapterContextualization(cur.id);
      }

      if (job.status === 'COMPLETED') {
        this.contextualizationJobId.set(null);
        const cur = this.selectedChapter();
        if (cur) this.loadChapterContextualization(cur.id);
        this.loadWorkContent(true);
        return job;
      }
      if (job.status === 'CANCELLED') {
        this.contextualizationJobId.set(null);
        throw new Error(job.errorMessage || 'O carregamento foi interrompido.');
      }
      if (job.status === 'FAILED') {
        this.contextualizationJobId.set(null);
        throw new Error(job.errorMessage || 'Não foi possível concluir o carregamento.');
      }
    }
  }

  protected async cancelContextualization(): Promise<void> {
    const workId = this.activeWork()?.id;
    const jobId = this.contextualizationJobId();
    if (!workId || !jobId || this.contextualizeCanceling()) return;
    this.contextualizeCanceling.set(true);
    this.contextualizeCancelRequested.set(true);
    this.contextualizeError.set('');
    try {
      const session = await firstValueFrom(this.state.getTechnicalSession());
      await firstValueFrom(this.http.post(
        `/api/works/${workId}/contextualize-jobs/${jobId}/cancel`,
        {},
        { headers: { 'X-CSRF-Token': session.csrfToken } },
      ));
      this.contextualizeAllMessage.set('Interrompendo o carregamento...');
    } catch {
      this.contextualizeCancelRequested.set(false);
      this.contextualizeError.set('Não foi possível interromper o carregamento. Tente novamente.');
    } finally {
      this.contextualizeCanceling.set(false);
    }
  }

  protected eventTypeLabel(eventType?: string): string {
    const map: Record<string, string> = {
      DEATH: 'Morte',
      THEFT: 'Roubo',
      BATTLE: 'Confronto',
      DISCOVERY: 'Descoberta',
      DESTRUCTION: 'Destruição',
      DISAPPEARANCE: 'Desaparecimento',
      APPEARANCE: 'Aparição',
      TRAVEL: 'Deslocamento',
      BIRTH: 'Nascimento',
      CREATION: 'Criação',
      TRANSFORMATION: 'Transformação',
      CUSTOM: 'Acontecimento',
    };
    return map[(eventType || '').toUpperCase()] ?? 'Acontecimento';
  }

  protected certaintyLabel(certainty?: string): string {
    const c = (certainty || '').toUpperCase();
    if (c === 'POSSIBLE') return 'Possível';
    if (c === 'SUSPECTED') return 'Suspeito';
    return 'Confirmado';
  }

  protected entitiesByKind(kind: 'PERSONAGEM' | 'LUGAR' | 'OBJETO' | 'ORGANIZACAO') {
    const list = this.chapterContext()?.entities ?? [];
    return list.filter((e) => (e.kind || 'PERSONAGEM').toUpperCase() === kind);
  }

  protected contentEntitiesByKind(kind: string) {
    return (this.workContent()?.entities ?? []).filter((entity) => entity.kind === kind);
  }

  protected entitiesForReference(type: AuthorReferenceType) {
    const kindByType: Record<AuthorReferenceType, string> = {
      CHARACTER: 'PERSONAGEM', REAL_PERSON: 'PESSOA_REAL', PLACE: 'LUGAR', OBJECT: 'OBJETO',
      ORGANIZATION: 'ORGANIZACAO', EVENT: 'EVENTO', OTHER: 'OUTRO',
    };
    const expectedKind = kindByType[type];
    return (this.workContent()?.entities ?? []).filter((entity) => entity.kind === expectedKind);
  }

  protected setAuthorContentType(type: AuthorReferenceType): void {
    this.authorContentType.set(type);
    const linkedEntityId = this.authorContentLinkedEntityId();
    if (linkedEntityId && !this.entitiesForReference(type).some((entity) => entity.id === linkedEntityId)) {
      this.authorContentLinkedEntityId.set('');
    }
  }

  protected setReferenceLinkTarget(referenceId: string, entityId: string): void {
    this.referenceLinkTargets.update((targets) => ({ ...targets, [referenceId]: entityId }));
  }

  protected linkedContentEntity(entityId: string) {
    return (this.workContent()?.entities ?? []).find((entity) => entity.id === entityId);
  }

  protected chapterContentEntitiesByKind(kind: string) {
    const sectionId = this.selectedChapter()?.id;
    if (!sectionId) return [];
    return (this.workContent()?.entities ?? [])
      .filter((entity) => entity.kind === kind)
      .map((entity) => ({ ...entity, appearances: entity.appearances.filter((appearance) => appearance.sectionId === sectionId) }))
      .filter((entity) => entity.appearances.length > 0);
  }

  protected chapterContentEvents() {
    const sectionId = this.selectedChapter()?.id;
    return (this.workContent()?.events ?? []).filter((event) => event.sectionId === sectionId);
  }

  protected loadWorkContent(force = false): void {
    const workId = this.activeWork()?.id;
    if (!workId || this.workContentLoading()) return;
    if (this.workContentWorkId && this.workContentWorkId !== workId) {
      this.workContent.set(null);
      this.workContentWorkId = '';
    }
    if (!force && this.workContentWorkId === workId && this.workContent()) return;
    this.workContentLoading.set(true);
    this.http.get<NonNullable<ReturnType<typeof this.workContent>>>(`/api/works/${workId}/contextualization/content`).subscribe({
      next: (content) => {
        this.workContent.set({ entities: content.entities ?? [], events: content.events ?? [], loadedChapterCount: content.loadedChapterCount ?? 0, staleChapterCount: content.staleChapterCount ?? 0 });
        this.workContentWorkId = workId;
        this.workContentLoading.set(false);
      },
      error: () => {
        this.workContent.set(null);
        this.workContentWorkId = '';
        this.workContentLoading.set(false);
      },
    });
  }

  protected async openCharacterMerge(source: { entityId?: string; name: string }): Promise<void> {
    const workId = this.activeWork()?.id;
    if (!workId || !source.entityId) return;
    this.mergeCharacterSource.set({ id: source.entityId, name: source.name });
    this.mergeCharacterTargetId.set('');
    this.mergeCharacterPreview.set(null);
    this.mergeCharacterError.set('');
    this.mergeCharacterSuccess.set('');
    this.mergeCharacterBusy.set(true);
    try {
      const catalogResponse = await firstValueFrom(this.http.get<{ items: Array<{ id: string; slug: string; scopeType: string }> }>('/api/catalogs'));
      const peopleCatalog = catalogResponse.items.find((item) => item.slug === 'personagens' && item.scopeType === 'WORKSPACE');
      if (!peopleCatalog) throw new Error('Catálogo de personagens não encontrado.');
      const entityResponse = await firstValueFrom(this.http.get<{ items: Array<{ id: string; name: string; scopeType: string; scopeId: string }> }>(`/api/entities?catalogId=${encodeURIComponent(peopleCatalog.id)}`));
      const candidates = entityResponse.items.filter((entity) => entity.scopeType === 'WORK' && entity.scopeId === workId && entity.id !== source.entityId);
      this.mergeCharacterCandidates.set(candidates.map(({ id, name }) => ({ id, name })));
      if (!candidates.length) throw new Error('Não há outro personagem nesta obra para unificar.');
    } catch (error) {
      this.mergeCharacterError.set(error instanceof Error ? error.message : 'Não foi possível carregar os personagens.');
      if (!this.mergeCharacterCandidates().length) this.mergeCharacterSource.set(null);
    } finally {
      this.mergeCharacterBusy.set(false);
    }
  }

  protected async previewCharacterMerge(): Promise<void> {
    const source = this.mergeCharacterSource();
    const targetEntityId = this.mergeCharacterTargetId();
    if (!source || !targetEntityId) return;
    this.mergeCharacterBusy.set(true);
    this.mergeCharacterError.set('');
    try {
      const session = await firstValueFrom(this.state.getTechnicalSession());
      this.mergeCharacterPreview.set(await firstValueFrom(this.http.post<{ aliasCount: number; mentionCount: number; chunkReferenceCount: number; eventParticipantCount: number; relationshipCount: number; conflicts: unknown[] }>('/api/entities/merge-preview', {
        sourceEntityId: source.id,
        targetEntityId,
      }, { headers: { 'X-CSRF-Token': session.csrfToken } })));
    } catch {
      this.mergeCharacterError.set('Não foi possível simular a unificação. Atualize a lista e tente novamente.');
      this.mergeCharacterPreview.set(null);
    } finally {
      this.mergeCharacterBusy.set(false);
    }
  }

  protected async confirmCharacterMerge(): Promise<void> {
    const source = this.mergeCharacterSource();
    const targetEntityId = this.mergeCharacterTargetId();
    if (!source || !targetEntityId || !this.mergeCharacterPreview()) return;
    this.mergeCharacterBusy.set(true);
    this.mergeCharacterError.set('');
    try {
      const session = await firstValueFrom(this.state.getTechnicalSession());
      const result = await firstValueFrom(this.http.post<{ id: string }>('/api/entities/merge', { sourceEntityId: source.id, targetEntityId }, {
        headers: { 'X-CSRF-Token': session.csrfToken },
      }));
      this.mergeCharacterSource.set(null);
      this.mergeCharacterPreview.set(null);
      this.mergeCharacterMergeId.set(result.id);
      this.mergeCharacterSuccess.set('Unificação concluída. As referências foram preservadas.');
      const sectionId = this.selectedChapter()?.id;
      if (sectionId) this.loadChapterContextualization(sectionId);
      this.loadWorkContent(true);
    } catch {
      this.mergeCharacterError.set('A unificação não foi concluída. Revise o estado atual das entidades.');
    } finally {
      this.mergeCharacterBusy.set(false);
    }
  }

  protected async undoCharacterMerge(): Promise<void> {
    const mergeId = this.mergeCharacterMergeId();
    if (!mergeId) return;
    this.mergeCharacterBusy.set(true);
    this.mergeCharacterError.set('');
    try {
      const session = await firstValueFrom(this.state.getTechnicalSession());
      await firstValueFrom(this.http.post(`/api/entity-merges/${mergeId}/undo`, {}, {
        headers: { 'X-CSRF-Token': session.csrfToken },
      }));
      this.mergeCharacterMergeId.set('');
      this.mergeCharacterSuccess.set('Unificação desfeita. As identidades e referências foram restauradas.');
      const sectionId = this.selectedChapter()?.id;
      if (sectionId) this.loadChapterContextualization(sectionId);
      this.loadWorkContent(true);
    } catch {
      this.mergeCharacterError.set('Não foi possível desfazer a unificação. Atualize o contexto e tente novamente.');
    } finally {
      this.mergeCharacterBusy.set(false);
    }
  }

  protected async contextualizeAllChapters(force = false): Promise<void> {
    const workId = this.activeWork()?.id;
    if (!workId || this.contextualizingAll()) return;
    this.contextualizingAll.set(true);
    this.contextualizeError.set('');
    this.contextualizeAllMessage.set('');
    try {
      const res = await this.runContextualizeJob(workId, '', force);
      this.contextualizeAllMessage.set(
        `${force ? 'Reprocessamento concluído' : 'Atualização concluída'}: ${res.updatedChapters} capítulo(s) processado(s), ${res.skippedChapters} sem mudanças (de ${res.totalChapters}).`,
      );
    } catch (err: any) {
      if (this.contextualizeCancelRequested()) {
        this.contextualizeAllMessage.set('Carregamento interrompido.');
        this.contextualizeError.set('');
      } else {
        const msg = err?.error?.detail || err?.error?.title || err?.message || 'Não foi possível carregar o conteúdo.';
        this.contextualizeError.set(msg);
      }
    } finally {
      this.contextualizingAll.set(false);
      this.contextualizationJobId.set(null);
      this.contextualizeCancelRequested.set(false);
      this.contextualizeCanceling.set(false);
      this.contextualizeProgress.set(null);
    }
  }

  protected askSuggestion(prompt: string): void {
    this.chatDraft.set(prompt);
    void this.sendManuscriptChat();
  }

  protected formatChatMarkdown(markdown: string): string {
    const escapeHtml = (value: string) =>
      value.replace(/[&<>"']/g, (char) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[char] ?? char);
    const inline = (value: string): string => {
      const tokens: string[] = [];
      const stash = (html: string) => {
        const token = `\uE000${tokens.length}\uE001`;
        tokens.push(html);
        return token;
      };
      let text = value.replace(/`([^`]+)`/g, (_match, code: string) => stash(`<code>${escapeHtml(code)}</code>`));
      text = text.replace(/\[([^\]]+)\]\((https?:\/\/[^\s)]+)\)/gi, (_match, label: string, href: string) => {
        try {
          const url = new URL(href);
          if (url.protocol !== 'http:' && url.protocol !== 'https:') return escapeHtml(label);
          return stash(`<a href="${escapeHtml(url.href)}" target="_blank" rel="noopener noreferrer">${escapeHtml(label)}</a>`);
        } catch {
          return escapeHtml(label);
        }
      });
      text = escapeHtml(text)
        .replace(/\*\*(.+?)\*\*/g, '<strong>$1</strong>')
        .replace(/__(.+?)__/g, '<strong>$1</strong>')
        .replace(/~~(.+?)~~/g, '<del>$1</del>')
        .replace(/(^|[\s(])\*([^*\n]+)\*(?=$|[\s).,!?:;])/g, '$1<em>$2</em>')
        .replace(/(^|[\s(])_([^_\n]+)_(?=$|[\s).,!?:;])/g, '$1<em>$2</em>');
      return text.replace(/\uE000(\d+)\uE001/g, (_match, index: string) => tokens[Number(index)] ?? '');
    };

    const lines = String(markdown ?? '').replace(/\r\n?/g, '\n').split('\n');
    const output: string[] = [];
    let paragraph: string[] = [];
    let listType: 'ul' | 'ol' | null = null;
    const flushParagraph = () => {
      if (paragraph.length) output.push(`<p>${paragraph.map(inline).join('<br>')}</p>`);
      paragraph = [];
    };
    const closeList = () => {
      if (listType) output.push(`</${listType}>`);
      listType = null;
    };
    const tableCells = (line: string): string[] => {
      const source = line.trim().replace(/^\|/, '').replace(/\|$/, '');
      const cells: string[] = [];
      let cell = '';
      let escaped = false;
      for (const char of source) {
        if (char === '|' && !escaped) { cells.push(cell.trim().replace(/\\\|/g, '|')); cell = ''; }
        else { cell += char; escaped = char === '\\' && !escaped; if (char !== '\\') escaped = false; }
      }
      cells.push(cell.trim().replace(/\\\|/g, '|'));
      return cells;
    };

    for (let index = 0; index < lines.length; index++) {
      const line = lines[index];
      const trimmed = line.trim();
      if (!trimmed) {
        flushParagraph();
        closeList();
        continue;
      }
      if (index + 1 < lines.length && trimmed.includes('|')) {
        const headers = tableCells(trimmed);
        const separators = tableCells(lines[index + 1]);
        if (headers.length > 0 && separators.length === headers.length && separators.every((cell) => /^:?-{3,}:?$/.test(cell))) {
          flushParagraph();
          closeList();
          const aligns = separators.map((cell) => cell.startsWith(':') && cell.endsWith(':') ? 'center' : cell.endsWith(':') ? 'right' : 'left');
          output.push('<table><thead><tr>' + headers.map((cell, cellIndex) => `<th style="text-align:${aligns[cellIndex]}">${inline(cell)}</th>`).join('') + '</tr></thead><tbody>');
          index += 2;
          while (index < lines.length && lines[index].trim().includes('|')) {
            const cells = tableCells(lines[index]);
            output.push('<tr>' + headers.map((_header, cellIndex) => `<td style="text-align:${aligns[cellIndex]}">${inline(cells[cellIndex] ?? '')}</td>`).join('') + '</tr>');
            index++;
          }
          output.push('</tbody></table>');
          index--;
          continue;
        }
      }
      if (trimmed.startsWith('```')) {
        flushParagraph();
        closeList();
        const code: string[] = [];
        index++;
        while (index < lines.length && !lines[index].trim().startsWith('```')) code.push(lines[index++]);
        output.push(`<pre><code>${escapeHtml(code.join('\n'))}</code></pre>`);
        continue;
      }
      if (/^(?:-{3,}|\*{3,}|_{3,})$/.test(trimmed)) {
        flushParagraph();
        closeList();
        output.push('<hr>');
        continue;
      }
      const heading = trimmed.match(/^(#{1,6})\s+(.+)$/);
      if (heading) {
        flushParagraph();
        closeList();
        const level = heading[1].length;
        output.push(`<h${level}>${inline(heading[2])}</h${level}>`);
        continue;
      }
      const quote = trimmed.match(/^>\s?(.*)$/);
      if (quote) {
        flushParagraph();
        closeList();
        output.push(`<blockquote>${inline(quote[1])}</blockquote>`);
        continue;
      }
      const unordered = trimmed.match(/^[-*+]\s+(.+)$/);
      const ordered = trimmed.match(/^\d+[.)]\s+(.+)$/);
      const nextListType = unordered ? 'ul' : ordered ? 'ol' : null;
      if (nextListType) {
        flushParagraph();
        if (listType !== nextListType) {
          closeList();
          output.push(`<${nextListType}>`);
          listType = nextListType;
        }
        output.push(`<li>${inline((unordered ?? ordered)![1])}</li>`);
        continue;
      }
      closeList();
      paragraph.push(trimmed);
    }
    flushParagraph();
    closeList();
    return output.join('');
  }

  protected clearManuscriptChat(): void {
    this.chatMessages.set([]);
    this.chatError.set('');
  }

  protected onChatKeydown(event: KeyboardEvent): void {
    if (event.key === 'Enter' && !event.shiftKey) {
      event.preventDefault();
      void this.sendManuscriptChat();
    }
  }

  private scrollChatToMessage(index: number): void {
    setTimeout(() => {
      const thread = this.chatThread()?.nativeElement;
      const message = thread?.querySelector<HTMLElement>(`[data-chat-message-index="${index}"]`);
      if (!thread || !message) return;
      const top = message.getBoundingClientRect().top - thread.getBoundingClientRect().top + thread.scrollTop;
      thread.scrollTo({ top: Math.max(0, top), behavior: 'smooth' });
    }, 0);
  }

  protected loadAuthorReferences(): void {
    const workId = this.activeWork()?.id;
    if (!workId) return;
    const requestId = ++this.authorReferencesRequest;
    this.authorReferencesLoading.set(true);
    this.authorReferences.set([]);
    this.http.get<{ items: AuthorReferenceItem[] }>(`/api/works/${workId}/author-references`).subscribe({
      next: (res) => { if (requestId === this.authorReferencesRequest) { if (this.activeWork()?.id === workId) this.authorReferences.set(res.items ?? []); this.authorReferencesLoading.set(false); } },
      error: () => { if (requestId === this.authorReferencesRequest) this.authorReferencesLoading.set(false); },
    });
  }

  protected loadAuthorNotes(): void {
    const workId = this.activeWork()?.id;
    if (!workId) return;
    const requestId = ++this.authorNotesRequest;
    this.authorNotesLoading.set(true);
    this.authorNotes.set([]);
    this.http.get<{ items: AuthorChapterNote[] }>(`/api/works/${workId}/chapter-notes`).subscribe({
      next: (res) => { if (requestId === this.authorNotesRequest) { if (this.activeWork()?.id === workId) this.authorNotes.set(res.items ?? []); this.authorNotesLoading.set(false); } },
      error: () => { if (requestId === this.authorNotesRequest) this.authorNotesLoading.set(false); },
    });
  }

  protected notesGroupedByChapter(): Array<{ sectionId: string; sectionTitle: string; items: AuthorChapterNote[] }> {
    const groups = new Map<string, { sectionId: string; sectionTitle: string; items: AuthorChapterNote[] }>();
    for (const note of this.authorNotes()) {
      let group = groups.get(note.sectionId);
      if (!group) { group = { sectionId: note.sectionId, sectionTitle: note.sectionTitle, items: [] }; groups.set(note.sectionId, group); }
      group.items.push(note);
    }
    const outline = this.outline();
    const order: string[] = [];
    const addChapters = (sections: SectionNode[]) => {
      for (const section of sections) {
        if (section.sectionType === 'CHAPTER') order.push(section.id);
        else if (section.children?.length) addChapters(section.children);
      }
    };
    if (outline) { addChapters(outline.parts); addChapters(outline.chapters); }
    const orderIndex = new Map(order.map((id, index) => [id, index]));
    return [...groups.values()].sort((a, b) => (orderIndex.get(a.sectionId) ?? Number.MAX_SAFE_INTEGER) - (orderIndex.get(b.sectionId) ?? Number.MAX_SAFE_INTEGER));
  }

  protected authorReferencesByType(type: string): AuthorReferenceItem[] {
    return this.authorReferences().filter((item) => item.type === type);
  }

  protected referenceTypeLabel(type: AuthorReferenceType): string {
    return ({ CHARACTER: 'Personagem', REAL_PERSON: 'Pessoa real', PLACE: 'Local', OBJECT: 'Objeto', ORGANIZATION: 'Organização', EVENT: 'Evento', OTHER: 'Referência' })[type] ?? 'Referência';
  }

  protected openAuthorContentModal(kind: 'reference' | 'note', existing?: AuthorReferenceItem | AuthorChapterNote): void {
    if (kind === 'note' && !this.selectedChapter()) return;
    this.authorContentModal.set(kind);
    this.authorContentEditingId.set(existing?.id ?? null);
    this.authorContentType.set(kind === 'reference' ? (existing as AuthorReferenceItem | undefined)?.type ?? 'CHARACTER' : 'OTHER');
    this.authorContentLinkedEntityId.set(kind === 'reference' ? (existing as AuthorReferenceItem | undefined)?.linkedEntityId ?? '' : '');
    this.authorContentTitle.set(existing?.title ?? '');
    this.authorContentHTML.set(existing?.contentHtml ?? '');
    this.authorContentError.set('');
    setTimeout(() => this.authorContentEditor()?.nativeElement.focus(), 0);
  }

  protected closeAuthorContentModal(): void {
    this.authorContentModal.set(null);
    this.authorContentEditingId.set(null);
    this.authorContentError.set('');
  }

  protected formatAuthorContent(command: string, value?: string): void {
    this.authorContentEditor()?.nativeElement.focus();
    document.execCommand('styleWithCSS', false, 'true');
    document.execCommand(command, false, value);
  }

  protected applyAuthorFontSize(sizePt: string): void {
    const size = Number(sizePt);
    const commandSize = size <= 9 ? '1' : size <= 10 ? '2' : size <= 12 ? '3' : size <= 16 ? '4' : size <= 20 ? '5' : size <= 28 ? '6' : '7';
    this.formatAuthorContent('fontSize', commandSize);
  }

  protected async saveAuthorContent(): Promise<void> {
    const workId = this.activeWork()?.id;
    const kind = this.authorContentModal();
    const editor = this.authorContentEditor()?.nativeElement;
    if (!workId || !kind || !editor) return;
    const contentHtml = editor.innerHTML.trim();
    const contentText = editor.innerText.trim();
    if (!contentText) { this.authorContentError.set('Escreva o conteúdo antes de salvar.'); return; }
    if (kind === 'note' && !this.authorContentEditingId() && !this.selectedChapter()) { this.authorContentError.set('Selecione um capítulo para associar a nota.'); return; }
    this.authorContentSaving.set(true);
    this.authorContentError.set('');
    try {
      const session = await firstValueFrom(this.state.getTechnicalSession());
      const headers = { 'X-CSRF-Token': session.csrfToken };
      const payload = { type: this.authorContentType(), title: this.authorContentTitle().trim(), contentHtml, contentText };
      const id = this.authorContentEditingId();
      if (kind === 'reference') {
        if (id) await firstValueFrom(this.http.patch(`/api/works/${workId}/author-references/${id}`, { ...payload, linkedEntityId: this.authorContentLinkedEntityId() }, { headers }));
        else await firstValueFrom(this.http.post(`/api/works/${workId}/author-references`, payload, { headers }));
        this.loadAuthorReferences();
      } else if (id) {
        await firstValueFrom(this.http.patch(`/api/works/${workId}/chapter-notes/${id}`, payload, { headers }));
        this.loadAuthorNotes();
      } else {
        const sectionId = this.selectedChapter()!.id;
        await firstValueFrom(this.http.post(`/api/works/${workId}/sections/${sectionId}/chapter-notes`, payload, { headers }));
        this.loadAuthorNotes();
      }
      this.closeAuthorContentModal();
    } catch (error: any) {
      this.authorContentError.set(error?.error?.detail || 'Não foi possível salvar. Tente novamente.');
    } finally {
      this.authorContentSaving.set(false);
    }
  }

  protected async deleteAuthorNote(note: AuthorChapterNote): Promise<void> {
    const workId = this.activeWork()?.id;
    if (!workId) return;
    try {
      const session = await firstValueFrom(this.state.getTechnicalSession());
      await firstValueFrom(this.http.delete(`/api/works/${workId}/chapter-notes/${note.id}`, { headers: { 'X-CSRF-Token': session.csrfToken } }));
      this.loadAuthorNotes();
    } catch { this.authorContentError.set('Não foi possível excluir a nota.'); }
  }

  protected async deleteAuthorReference(reference: AuthorReferenceItem): Promise<void> {
    const workId = this.activeWork()?.id;
    if (!workId) return;
    try {
      const session = await firstValueFrom(this.state.getTechnicalSession());
      await firstValueFrom(this.http.delete(`/api/works/${workId}/author-references/${reference.id}`, { headers: { 'X-CSRF-Token': session.csrfToken } }));
      this.loadAuthorReferences();
    } catch { this.authorContentError.set('Não foi possível excluir o conteúdo.'); }
  }

  protected async linkReferenceToContent(reference: AuthorReferenceItem, linkedEntityId: string): Promise<void> {
    const workId = this.activeWork()?.id;
    if (!workId || linkedEntityId === reference.linkedEntityId) return;
    this.referenceLinkErrors.update((errors) => ({ ...errors, [reference.id]: '' }));
    try {
      const session = await firstValueFrom(this.state.getTechnicalSession());
      await firstValueFrom(this.http.patch(`/api/works/${workId}/author-references/${reference.id}`, { type: reference.type, title: reference.title, contentHtml: reference.contentHtml, contentText: reference.contentText, linkedEntityId }, { headers: { 'X-CSRF-Token': session.csrfToken } }));
      const linkedEntityName = this.workContent()?.entities.find((item) => item.id === linkedEntityId)?.name ?? '';
      this.authorReferences.update((items) => items.map((item) => item.id === reference.id ? { ...item, linkedEntityId, linkedEntityName } : item));
      this.referenceLinkTargets.update((targets) => ({ ...targets, [reference.id]: linkedEntityId }));
      this.referenceLinkErrors.update((errors) => ({ ...errors, [reference.id]: '' }));
    } catch (error) {
      const body = error instanceof HttpErrorResponse ? error.error as { title?: string; detail?: string } : null;
      const message = body?.detail || body?.title || 'Não foi possível salvar o vínculo. Tente selecionar novamente.';
      this.referenceLinkErrors.update((errors) => ({ ...errors, [reference.id]: message }));
    }
  }

  protected async sendManuscriptChat(): Promise<void> {
    const workId = this.activeWork()?.id;
    const question = this.chatDraft().trim();
    if (!workId || !question || this.chatSending()) return;
    const history = this.chatMessages().slice(-6).map((m) => ({ role: m.role, content: m.content }));
    this.chatMessages.update((msgs) => [...msgs, { role: 'user', content: question }]);
    const responseMessageIndex = this.chatMessages().length;
    this.chatDraft.set('');
    this.chatSending.set(true);
    this.chatError.set('');
    try {
      const session = await new Promise<{ csrfToken: string }>((resolve, reject) => {
        this.state.getTechnicalSession().subscribe({ next: resolve, error: reject });
      });
      const res = await new Promise<{
        answer: string;
        sources?: Array<{ sectionId: string; chapterTitle: string; chunkIndex: number; source: string; excerpt: string }>;
      }>((resolve, reject) => {
        this.http.post<{
          answer: string;
          sources?: Array<{ sectionId: string; chapterTitle: string; chunkIndex: number; source: string; excerpt: string }>;
        }>(
          `/api/works/${workId}/chat`,
          { question, history },
          { headers: { 'X-CSRF-Token': session.csrfToken } },
        ).subscribe({ next: resolve, error: reject });
      });
      this.chatMessages.update((msgs) => [
        ...msgs,
        {
          role: 'assistant',
          content: res.answer,
          sources: Array.isArray(res.sources) ? res.sources : [],
        },
      ]);
      this.scrollChatToMessage(responseMessageIndex);
    } catch (err: any) {
      const msg = err?.error?.detail || err?.error?.title || 'Não foi possível responder à pergunta.';
      this.chatError.set(msg);
    } finally {
      this.chatSending.set(false);
    }
  }

  protected jumpToChatSource(sectionId: string, excerpt = '', sourceOffset?: number): void {
    const data = this.outline();
    if (!data) return;
    const found = this.findChapterInOutline(data, sectionId);
    if (found) {
      this.pendingSourceExcerpt = excerpt.trim() ? { sectionId, text: excerpt.trim(), sourceOffset } : null;
      if (this.selectedChapter()?.id === sectionId && this.editor) {
        this.applyPendingSourceHighlight(sectionId);
        return;
      }
      this.selectChapter(found.chapter, found.part);
    }
  }

  private sourceHighlightTimer: ReturnType<typeof setTimeout> | null = null;

  private applyPendingSourceHighlight(sectionId: string): void {
    const pending = this.pendingSourceExcerpt;
    const editor = this.editor;
    if (!pending || pending.sectionId !== sectionId || !editor) return;
    this.pendingSourceExcerpt = null;
    const needle = pending.text.replace(/^\s*…/, '').replace(/…\s*$/, '').replace(/\s+/g, ' ').trim();
    const doc = editor.state.doc;
    let flattened = '';
    const positions: number[] = [];
    let previousEnd = -1;
    doc.descendants((node, pos) => {
      if (!node.isText || !node.text) return;
      if (previousEnd >= 0 && pos > previousEnd) {
        flattened += ' ';
        positions.push(-1);
      }
      for (let i = 0; i < node.text.length; i++) positions.push(pos + i);
      flattened += node.text;
      previousEnd = pos + node.nodeSize;
    });
    let start = typeof pending.sourceOffset === 'number' ? pending.sourceOffset : flattened.indexOf(needle);
    let matched = needle;
    if (start >= 0 && typeof pending.sourceOffset === 'number') {
      const target = pending.text.slice(0, 90).trim();
      const nearStart = Math.max(0, start - 4);
      const nearEnd = Math.min(flattened.length, start + target.length + 4);
      const local = flattened.slice(nearStart, nearEnd).indexOf(target);
      if (local >= 0) start = nearStart + local;
      matched = target;
    } else if (start < 0 && needle.length > 180) {
      matched = needle.slice(0, 180);
      start = flattened.indexOf(matched);
    }
    if (start < 0) return;
    let end = start + matched.length;
    while (start < end && positions[start] < 0) start++;
    while (end > start && positions[end - 1] < 0) end--;
    const from = positions[start];
    const to = positions[end - 1] + 1;
    if (from < 1 || to <= from) return;
    editor.chain().focus().setTextSelection({ from, to }).scrollIntoView().run();
    const view = editor.view;
    const decorations = DecorationSet.create(view.state.doc, [Decoration.inline(from, to, { class: 'context-source-highlight' })]);
    view.dispatch(view.state.tr.setMeta(sourceHighlightPluginKey, decorations));
    if (this.sourceHighlightTimer) clearTimeout(this.sourceHighlightTimer);
    this.sourceHighlightTimer = setTimeout(() => {
      if (this.editor) this.editor.view.dispatch(this.editor.state.tr.setMeta(sourceHighlightPluginKey, DecorationSet.empty));
      this.sourceHighlightTimer = null;
    }, 3500);
  }

  private loadChapterNotes(chapterId: string): void {
    const subject = this.state.userSubject() || 'anon';
    this.chapterNotes.set(localStorage.getItem(`bear-lore.notes.${subject}.${chapterId}`) ?? '');
  }

  protected updateChapterNotes(value: string): void {
    this.chapterNotes.set(value);
    const chapterId = this.selectedChapter()?.id;
    if (!chapterId) return;
    const subject = this.state.userSubject() || 'anon';
    localStorage.setItem(`bear-lore.notes.${subject}.${chapterId}`, value);
  }

  private resetEditorState(): void {
    this.activeWork.set(null);
    this.manuscriptId.set(null);
    this.outline.set(null);
    this.selectedPartId.set(null);
    this.selectedChapter.set(null);
    this.selectedPartName.set(null);
    this.recoveredDraftNotice.set('');
    this.saveStatus.set('Pronto');
    this.chapterMatches.set([]);
    this.fullReviewJob.set(null);
    this.chapterContext.set(null);
    this.contextualizingAll.set(false);
    this.contextualizationJobId.set(null);
    this.contextualizeCanceling.set(false);
    this.contextualizeCancelRequested.set(false);
    this.contextualizeError.set('');
    this.chatMessages.set([]);
    this.chatDraft.set('');
    this.chatSending.set(false);
    this.chatError.set('');
    this.styleReport.set(null);
    this.styleReviewModel.set('');
    this.stylePatterns.set([]);
    this.styleReviewError.set('');
    this.styleReviewLoading.set(false);
    this.updateCounts('');
  }

  private loadReviewPreferences(workId: string): void {
    this.reviewService.getPreferences(workId).subscribe({
      next: (prefs) => this.reviewPrefs.set(prefs),
      error: () => this.reviewPrefs.set({ language: 'pt-BR', autoReview: true, disabledRules: [] }),
    });
  }

  protected toggleAutoReview(): void {
    const workId = this.workId();
    const next: ReviewPreferences = { ...this.reviewPrefs(), autoReview: !this.reviewPrefs().autoReview };
    this.reviewPrefs.set(next);
    if (!next.autoReview) {
      this.chapterMatches.set([]);
      this.applyReviewDecorations([]);
    } else {
      this.reviewCurrentChapter();
    }
    if (workId) {
      this.reviewService.savePreferences(workId, next).subscribe();
    }
  }

  protected changeReviewLanguage(language: string): void {
    const workId = this.workId();
    const next: ReviewPreferences = { ...this.reviewPrefs(), language };
    this.reviewPrefs.set(next);
    if (workId) {
      this.reviewService.savePreferences(workId, next).subscribe(() => this.reviewCurrentChapter());
    }
  }

  protected disableRule(ruleId: string): void {
    const workId = this.workId();
    if (!ruleId || !workId) return;
    const current = this.reviewPrefs();
    if (current.disabledRules.includes(ruleId)) return;
    const next: ReviewPreferences = { ...current, disabledRules: [...current.disabledRules, ruleId] };
    this.reviewPrefs.set(next);
    this.chapterMatches.update((list) => list.filter((m) => m.ruleId !== ruleId));
    this.applyReviewDecorations(this.visibleReviewMatches());
    this.reviewService.savePreferences(workId, next).subscribe();
  }

  protected enableRule(ruleId: string): void {
    const workId = this.workId();
    if (!workId) return;
    const next: ReviewPreferences = {
      ...this.reviewPrefs(),
      disabledRules: this.reviewPrefs().disabledRules.filter((r) => r !== ruleId),
    };
    this.reviewPrefs.set(next);
    this.reviewService.savePreferences(workId, next).subscribe(() => this.reviewCurrentChapter());
  }

  private scheduleAutoReview(): void {
    if (this.reviewDebounceTimer) clearTimeout(this.reviewDebounceTimer);
    this.reviewDebounceTimer = setTimeout(() => {
      this.runChapterReview(false);
    }, 800);
  }

  private buildBlockTextWithPosMap(blockNode: any, blockStartPos: number): { text: string; map: number[] } {
    let text = '';
    const map: number[] = [];
    blockNode.descendants((child: any, relPos: number) => {
      if (child.isText && child.text) {
        const absStart = blockStartPos + 1 + relPos;
        for (let i = 0; i < child.text.length; i++) {
          map.push(absStart + i);
        }
        text += child.text;
      } else if (child.type.name === 'hardBreak') {
        map.push(blockStartPos + 1 + relPos);
        text += '\n';
      }
    });
    return { text, map };
  }

  protected reviewCurrentChapter(): void {
    this.runChapterReview(true);
  }

  protected setReviewFilter(filter: 'all' | ReviewCategory): void {
    this.reviewFilter.set(filter);
    this.applyReviewDecorations(this.visibleReviewMatches());
  }

  protected reviewCurrentChapterStyle(): void {
    const workId = this.workId();
    const chapterId = this.selectedChapter()?.id;
    if (!this.editor || !workId || !chapterId || this.styleReviewLoading()) return;
    let sourceText = '';
    const sourceMap: number[] = [];
    this.editor.state.doc.forEach((node, offset) => {
      if (!node.isTextblock) return;
      const block = this.buildBlockTextWithPosMap(node, offset);
      if (block.text.trim()) {
        if (sourceText.length > 0) {
          sourceText += '\n\n';
          sourceMap.push(offset, offset);
        }
        sourceText += block.text;
        sourceMap.push(...block.map);
      }
    });
    if (!sourceText.trim()) {
      this.styleReviewError.set('Escreva algum conteúdo antes de pedir sugestões de estilo.');
      return;
    }
    this.styleReviewError.set('');
    this.styleReport.set(null);
    this.styleReviewModel.set('');
    this.stylePatterns.set([]);
    this.styleReviewLoading.set(true);
    this.contextPanelOpen.set(true);
    this.contextTab.set('review');
    this.setReviewFilter('style');
    const seq = this.reviewDocSeq;
    this.runChapterReview(false);
    this.reviewService.checkStyle(workId, sourceText, this.reviewPrefs().language).subscribe({
      next: (res) => {
        this.styleReviewLoading.set(false);
        if (seq !== this.reviewDocSeq || this.selectedChapter()?.id !== chapterId) return;
        if (!res.available) {
          this.styleReviewError.set('A revisão de estilo não está disponível. Confira o provedor de IA configurado para revisão.');
          return;
        }
        this.styleReport.set(res.report);
        this.styleReviewModel.set(res.model || '');
        this.stylePatterns.set(res.patterns || []);
        const mapped = res.matches.map((match) => {
          const from = sourceMap[match.offset];
          const toPosition = sourceMap[match.offset + match.length - 1];
          return { ...match, from, to: toPosition === undefined ? undefined : toPosition + 1 };
        }).filter((match) => match.from !== undefined && match.to !== undefined && match.to > match.from);
        const current = this.chapterMatches().filter((match) => !match.ruleId.startsWith('AI_STYLE:'));
        this.chapterMatches.set([...current, ...mapped]);
        const job = this.fullReviewJob();
        if (job) {
          this.fullReviewJob.set({
            ...job,
            results: job.results.map((result) => result.chapterId === chapterId
              ? { ...result, matches: [...result.matches.filter((match) => !match.ruleId.startsWith('AI_STYLE:')), ...mapped] }
              : result),
          });
        }
        this.applyReviewDecorations(this.visibleReviewMatches());
      },
      error: (error) => {
        this.styleReviewLoading.set(false);
        const status = Number(error?.status || 0);
        const serverMessage = String(error?.error?.title || '').trim();
        this.styleReviewError.set(serverMessage || (status === 503
          ? 'A análise não conseguiu concluir. Verifique se Revisão assistida está habilitada em Configurações; se já estiver, tente novamente com um modelo mais rápido.'
          : 'Não foi possível analisar o estilo deste capítulo. Tente novamente.'));
      },
    });
  }

  private runChapterReview(openPanel: boolean): void {
    const workId = this.workId();
    const chapterId = this.selectedChapter()?.id;
    if (!this.editor || !workId || !chapterId) return;
    if (openPanel) {
      this.fullReviewJob.set(null);
      this.contextPanelOpen.set(true);
      this.contextTab.set('review');
      this.reviewLoading.set(true);
    }

    let fullText = '';
    const fullMap: number[] = [];
    this.editor.state.doc.forEach((node, offset) => {
      if (!node.isTextblock) return;
      const { text, map } = this.buildBlockTextWithPosMap(node, offset);
      if (text.trim()) {
        if (fullText.length > 0) {
          fullText += '\n\n';
          fullMap.push(offset, offset);
        }
        fullText += text;
        fullMap.push(...map);
      }
    });
    if (!fullText.trim()) {
      this.chapterMatches.set([]);
      this.applyReviewDecorations([]);
      if (openPanel) this.reviewLoading.set(false);
      return;
    }

    const seq = this.reviewDocSeq;
    this.reviewService.checkText(workId, fullText, this.reviewPrefs().language).subscribe({
      next: (res) => {
        if (openPanel) this.reviewLoading.set(false);
        if (seq !== this.reviewDocSeq || this.selectedChapter()?.id !== chapterId) return;
        this.reviewAvailable.set(res.available);
        if (!res.available) return;
        const mapped = res.matches
          .map((m) => {
            const from = fullMap[m.offset];
            const toBase = fullMap[m.offset + m.length - 1];
            const to = toBase !== undefined ? toBase + 1 : undefined;
            return { ...m, from, to };
          })
          .filter((m) => m.from !== undefined && m.to !== undefined && m.to! > m.from!);
        const currentStyleMatches = this.chapterMatches().filter((match) => match.ruleId.startsWith('AI_STYLE:'));
        this.chapterMatches.set([...mapped, ...currentStyleMatches]);
        const currentJob = this.fullReviewJob();
        if (!openPanel && currentJob && currentJob.results) {
          const updatedResults = currentJob.results.map((entry) =>
            entry.chapterId === chapterId
              ? { ...entry, matches: [...mapped, ...entry.matches.filter((match) => match.ruleId.startsWith('AI_STYLE:'))] }
              : entry
          );
          this.fullReviewJob.set({ ...currentJob, results: updatedResults });
        }
        this.applyReviewDecorations(this.visibleReviewMatches());
      },
      error: () => {
        if (openPanel) this.reviewLoading.set(false);
        this.reviewAvailable.set(false);
      },
    });
  }

  private applyReviewDecorations(matches: ReviewMatch[]): void {
    if (!this.editor) return;
    const { view } = this.editor;
    const docSize = view.state.doc.content.size;
    const decos: Decoration[] = [];
    for (const m of matches) {
      if (m.from !== undefined && m.to !== undefined && m.from >= 0 && m.to <= docSize && m.to > m.from) {
        decos.push(Decoration.inline(m.from, m.to, { class: `review-mark review-${m.category}`, 'data-review-id': m.id }));
      }
    }
    view.dispatch(view.state.tr.setMeta(reviewPluginKey, DecorationSet.create(view.state.doc, decos)));
  }

  protected applySuggestion(match: ReviewMatch, replacement: string): void {
    if (!this.editor || match.from === undefined || match.to === undefined) return;
    const currentText = this.editor.state.doc.textBetween(match.from, match.to);
    if (match.matchedText && currentText !== match.matchedText) {
      this.reviewCurrentChapter();
      return;
    }
    this.editor.chain().focus().command(({ tr }) => {
      tr.insertText(replacement, match.from!, match.to!);
      return true;
    }).run();
    this.chapterMatches.update((list) => list.filter((m) => m.id !== match.id));
    this.applyReviewDecorations(this.visibleReviewMatches());
  }

  protected focusMatch(match: ReviewMatch): void {
    if (match.chapterId && match.chapterId !== this.selectedChapter()?.id) {
      const out = this.outline();
      if (out) {
        const found = this.findChapterInOutline(out, match.chapterId);
        if (found) {
          this.selectChapter(found.chapter, found.part);
          return;
        }
      }
    }
    if (this.editor && match.from !== undefined && match.to !== undefined) {
      this.editor.chain().focus().setTextSelection({ from: match.from, to: match.to }).scrollIntoView().run();
    }
  }

  protected ignoreOccurrence(match: ReviewMatch): void {
    this.ignoredOccurrences.update((s) => new Set(s).add(match.id));
    this.applyReviewDecorations(this.visibleReviewMatches());
  }

  protected ignoreAllOccurrences(word: string): void {
    const norm = word.trim().toLowerCase();
    if (!norm) return;
    this.ignoredWords.update((s) => new Set(s).add(norm));
    this.applyReviewDecorations(this.visibleReviewMatches());
  }

  protected addTermToPersonal(term: string): void {
    const cleaned = term.trim();
    if (!cleaned) return;
    this.reviewService.addPersonalTerm(cleaned).subscribe({
      next: () => {
        this.ignoreAllOccurrences(cleaned);
        if (this.dictionariesModalOpen()) this.loadDictionaries();
      },
    });
  }

  protected addTermToWork(term: string): void {
    const workId = this.workId();
    const cleaned = term.trim();
    if (!workId || !cleaned) return;
    this.reviewService.addWorkTerm(workId, cleaned).subscribe({
      next: () => {
        this.ignoreAllOccurrences(cleaned);
        if (this.dictionariesModalOpen()) this.loadDictionaries();
      },
    });
  }

  protected openDictionariesModal(): void {
    this.dictNewTerm.set('');
    this.dictSearch.set('');
    this.dictionariesModalOpen.set(true);
    this.loadDictionaries();
  }

  private loadDictionaries(): void {
    this.reviewService.listPersonalDictionary().subscribe({
      next: (res) => this.personalTerms.set(res.items ?? []),
    });
    const workId = this.workId();
    if (workId) {
      this.reviewService.listWorkDictionary(workId).subscribe({
        next: (res) => this.workTerms.set(res.items ?? []),
      });
    }
  }

  protected addDictionaryTermFromModal(): void {
    const term = this.dictNewTerm().trim();
    if (!term) return;
    if (this.dictTab() === 'personal') {
      this.reviewService.addPersonalTerm(term).subscribe({
        next: () => {
          this.dictNewTerm.set('');
          this.loadDictionaries();
          this.reviewCurrentChapter();
        },
      });
    } else {
      const workId = this.workId();
      if (!workId) return;
      this.reviewService.addWorkTerm(workId, term).subscribe({
        next: () => {
          this.dictNewTerm.set('');
          this.loadDictionaries();
          this.reviewCurrentChapter();
        },
      });
    }
  }

  protected removeDictionaryTerm(item: DictionaryTerm): void {
    if (this.dictTab() === 'personal') {
      this.reviewService.removePersonalTerm(item.id).subscribe({
        next: () => {
          this.loadDictionaries();
          this.reviewCurrentChapter();
        },
      });
    } else {
      const workId = this.workId();
      if (!workId) return;
      this.reviewService.removeWorkTerm(workId, item.id).subscribe({
        next: () => {
          this.loadDictionaries();
          this.reviewCurrentChapter();
        },
      });
    }
  }

  protected openReviewSettingsModal(): void {
    this.reviewSettingsModalOpen.set(true);
  }

  protected startFullManuscriptReview(): void {
    const workId = this.workId();
    if (!workId) return;
    this.contextPanelOpen.set(true);
    this.contextTab.set('review');
    this.reviewService.startFullReviewJob(workId, this.reviewPrefs().language).subscribe({
      next: (job) => {
        this.fullReviewJob.set(job);
        this.pollFullReviewJob(workId, job.id);
      },
    });
  }

  private pollFullReviewJob(workId: string, jobId: string): void {
    if (this.reviewPollTimer) clearTimeout(this.reviewPollTimer);
    this.reviewPollTimer = setTimeout(() => {
      this.reviewService.getFullReviewJob(workId, jobId).subscribe({
        next: (job) => {
          this.fullReviewJob.set(job);
          if (job.status === 'QUEUED' || job.status === 'RUNNING') {
            this.pollFullReviewJob(workId, jobId);
          }
        },
      });
    }, 800);
  }

  protected cancelFullManuscriptReview(): void {
    const workId = this.workId();
    const job = this.fullReviewJob();
    if (!workId || !job) return;
    if (this.reviewPollTimer) clearTimeout(this.reviewPollTimer);
    this.reviewService.cancelFullReviewJob(workId, job.id).subscribe({
      next: () => {
        this.fullReviewJob.update((j) => (j ? { ...j, status: 'CANCELLED' } : null));
      },
    });
  }

  protected countByCategory(cat: ReviewCategory): number {
    return this.allMatchesForFilter().filter((m) => m.category === cat).length;
  }

  protected categoryLabel(cat: ReviewCategory): string {
    if (cat === 'spell') return 'ORTOGRAFIA';
    if (cat === 'style') return 'ESTILO';
    return 'GRAMÁTICA';
  }

  protected styleReportInterventionPercent(report: StyleEditorialReport): string {
    if (!report.paragraphsAnalyzed) return '0,0';
    return ((report.paragraphsWithIntervention / report.paragraphsAnalyzed) * 100).toLocaleString('pt-BR', { minimumFractionDigits: 1, maximumFractionDigits: 1 });
  }
}
