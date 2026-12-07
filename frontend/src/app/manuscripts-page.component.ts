import { HttpClient } from '@angular/common/http';
import { ChangeDetectionStrategy, Component, DestroyRef, ElementRef, computed, effect, inject, signal, viewChild } from '@angular/core';
import { ActivatedRoute, Router } from '@angular/router';
import { Editor, Extension, Mark, Node } from '@tiptap/core';
import Paragraph from '@tiptap/extension-paragraph';
import TextAlign from '@tiptap/extension-text-align';
import Underline from '@tiptap/extension-underline';
import { Plugin, PluginKey } from '@tiptap/pm/state';
import { Decoration, DecorationSet, EditorView } from '@tiptap/pm/view';
import StarterKit from '@tiptap/starter-kit';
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
import { DictionaryTerm, ManuscriptReviewJob, ReviewCategory, ReviewMatch, ReviewPreferences, ReviewService } from './review.service';

const reviewPluginKey = new PluginKey<DecorationSet>('review-highlights');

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
  | 'indentFirstLine' | 'noIndent' | 'footnote'
  | 'heading1' | 'heading2' | 'heading3' | 'clearFormatting'
  | 'alignLeft' | 'alignCenter' | 'alignRight' | 'alignJustify';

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
            <div>◈</div>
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
            <div>▤</div>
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
                    <svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect x="9" y="9" width="13" height="13" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/></svg>
                  </button>
                  <button class="btn btn-sm btn-outline-danger work-card-icon-btn" type="button" aria-label="Apagar" title="Apagar manuscrito" (click)="openDeleteWorkModal(work)">
                    <svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><polyline points="3 6 5 6 21 6"/><path d="M19 6l-1 14a2 2 0 0 1-2 2H8a2 2 0 0 1-2-2L5 6"/><path d="M10 11v6"/><path d="M14 11v6"/><path d="M9 6V4a1 1 0 0 1 1-1h4a1 1 0 0 1 1 1v2"/></svg>
                  </button>
                </div>
              </article>
            }
          </div>
        }
      </section>
    } @else {
      <section class="manuscript-studio" [class.context-hidden]="!contextPanelOpen()" [class.tree-hidden]="!treePanelOpen()" aria-label="Editor de manuscrito">
        @if (treePanelOpen()) {
          <aside class="manuscript-tree" aria-label="Estrutura do manuscrito">
            <div class="tree-header">
              <button class="tree-back-btn" type="button" (click)="backToList()">← Manuscritos</button>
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
                @for (part of out.parts; track part.id) {
                  <div class="tree-group">
                    <div class="tree-row">
                      <button type="button" class="tree-node tree-part" [class.selected]="selectedPartId() === part.id" (click)="selectPart(part)">
                        <span>{{ isCollapsed(part.id) ? '▸' : '▾' }} {{ part.title }}</span>
                      </button>
                      <button type="button" class="tree-inline-add" [attr.aria-label]="'Adicionar capítulo em ' + part.title" title="Adicionar capítulo" (click)="openSectionModal('CHAPTER', part.id)">+</button>
                    </div>
                    @if (!isCollapsed(part.id)) {
                      <div class="tree-children">
                        @if (!part.children || part.children.length === 0) {
                          <p class="tree-empty-sub">Nenhum capítulo nesta parte.</p>
                        } @else {
                          @for (chapter of part.children; track chapter.id) {
                            <div class="tree-row tree-chapter-row">
                              <button type="button" class="tree-node tree-chapter" [class.selected]="selectedChapter()?.id === chapter.id" (click)="selectChapter(chapter, part)">
                                <svg class="tree-chapter-icon" width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"/><polyline points="14 2 14 8 20 8"/></svg>
                                <span>{{ chapter.title }}</span>
                              </button>
                              <button type="button" class="tree-inline-delete" [attr.aria-label]="'Excluir ' + chapter.title" title="Excluir capítulo" (click)="openDeleteChapterModal(chapter); $event.stopPropagation()">
                                <svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><polyline points="3 6 5 6 21 6"/><path d="M19 6l-1 14a2 2 0 0 1-2 2H8a2 2 0 0 1-2-2L5 6"/><path d="M10 11v6"/><path d="M14 11v6"/><path d="M9 6V4a1 1 0 0 1 1-1h4a1 1 0 0 1 1 1v2"/></svg>
                              </button>
                            </div>
                          }
                        }
                      </div>
                    }
                  </div>
                }
                @for (chapter of out.chapters; track chapter.id) {
                  <div class="tree-group">
                    <div class="tree-row tree-chapter-row">
                      <button type="button" class="tree-node tree-chapter" [class.selected]="selectedChapter()?.id === chapter.id" (click)="selectChapter(chapter, null)">
                        <svg class="tree-chapter-icon" width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"/><polyline points="14 2 14 8 20 8"/></svg>
                        <span>{{ chapter.title }}</span>
                      </button>
                      <button type="button" class="tree-inline-delete" [attr.aria-label]="'Excluir ' + chapter.title" title="Excluir capítulo" (click)="openDeleteChapterModal(chapter); $event.stopPropagation()">
                        <svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><polyline points="3 6 5 6 21 6"/><path d="M19 6l-1 14a2 2 0 0 1-2 2H8a2 2 0 0 1-2-2L5 6"/><path d="M10 11v6"/><path d="M14 11v6"/><path d="M9 6V4a1 1 0 0 1 1-1h4a1 1 0 0 1 1 1v2"/></svg>
                      </button>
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
                        <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><polyline points="15 18 9 12 15 6"/></svg>
                      </button>
                      <button type="button" class="chapter-nav-btn" aria-label="Próximo capítulo" title="Próximo capítulo" [disabled]="!nextChapter()" (click)="goToNextChapter()">
                        <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><polyline points="9 18 15 12 9 6"/></svg>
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
              <p>{{ selectedChapter() ? 'Rascunho em andamento' : 'Escolha um capítulo na árvore estrutural para editar' }}</p>
            </div>
            <div class="editor-heading-actions">
              <span class="save-indicator" data-testid="save-status">● {{ saveStatus() }}</span>
              <button class="btn btn-sm btn-primary save-btn" type="button" [disabled]="!selectedChapter()" (click)="runCommand('save')">
                <svg class="save-icon" width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M19 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h11l5 5v11a2 2 0 0 1-2 2z"/><polyline points="17 21 17 13 7 13 7 21"/><polyline points="7 3 7 8 15 8"/></svg>
                <span>Salvar</span>
              </button>
              <button class="btn btn-sm btn-outline-secondary export-btn" type="button" [disabled]="!manuscriptId()" aria-label="Exportar manuscrito" title="Exportar manuscrito" (click)="openExportModal()">
                <svg class="export-icon" width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><polyline points="7 10 12 15 17 10"/><line x1="12" y1="15" x2="12" y2="3"/></svg>
                <span>Exportar</span>
              </button>
              <button class="btn btn-sm btn-outline-secondary icon-btn" type="button" aria-label="Configurações de página" title="Configurações de página e margens" (click)="openPageSettingsModal('margins')">⚙</button>
              <button class="btn btn-sm btn-outline-secondary icon-btn" type="button" [class.active]="treePanelOpen()" [attr.aria-pressed]="treePanelOpen()" [attr.aria-label]="treePanelOpen() ? 'Ocultar estrutura' : 'Estrutura'" [title]="treePanelOpen() ? 'Ocultar estrutura' : 'Mostrar estrutura'" (click)="treePanelOpen.set(!treePanelOpen())">◧</button>
              <button class="btn btn-sm btn-outline-secondary icon-btn" type="button" [class.active]="contextPanelOpen()" [attr.aria-pressed]="contextPanelOpen()" [attr.aria-label]="contextPanelOpen() ? 'Ocultar painel contextual' : 'Painel contextual'" [title]="contextPanelOpen() ? 'Ocultar painel contextual' : 'Mostrar painel contextual'" (click)="contextPanelOpen.set(!contextPanelOpen())">◫</button>
              <button class="btn btn-sm btn-outline-secondary icon-btn" type="button" aria-label="Atalhos" title="Atalhos de teclado" (click)="shortcutsOpen.set(true)">⌨</button>
              <button class="btn btn-sm btn-outline-secondary icon-btn" type="button" [class.active]="state.focusMode()" [attr.aria-pressed]="state.focusMode()" [attr.aria-label]="state.focusMode() ? 'Sair do modo foco' : 'Modo foco'" [title]="state.focusMode() ? 'Sair do modo foco' : 'Modo foco'" (click)="toggleFocusMode()">⛶</button>
            </div>
          </header>

          @if (recoveredDraftNotice()) {
            <p class="editor-notice" data-testid="draft-recovered">{{ recoveredDraftNotice() }}</p>
          }

          <div class="editor-toolbar" role="toolbar" aria-label="Ferramentas de formatação">
            <div class="toolbar-group" role="group" aria-label="Estilos e formatação básica">
              <select class="style-select" aria-label="Estilo literário" title="Estilo literário" [value]="activeLiteraryStyle()" (change)="applyLiteraryStyle($any($event.target).value)">
                <option value="body">Corpo do texto</option>
                <option value="first-paragraph">Primeiro parágrafo</option>
                <option value="subtitle">Subtítulo</option>
                <option value="heading1">Título 1</option>
                <option value="heading2">Título 2</option>
                <option value="heading3">Título 3</option>
                <option value="epigraph">Epígrafe</option>
                <option value="quote">Citação</option>
                <option value="letter">Carta</option>
                <option value="poem">Poema</option>
                @if (reusableStyles().length > 0) {
                  <optgroup label="Estilos personalizados">
                    @for (st of reusableStyles(); track st.id) {
                      <option [value]="'custom:' + st.id">{{ st.name }}</option>
                    }
                  </optgroup>
                }
              </select>
              <span class="toolbar-divider" aria-hidden="true"></span>
              <select class="toolbar-select toolbar-font-select" aria-label="Fonte do texto" title="Fonte do texto selecionado" [value]="activeInlineFontFamily()" (change)="applyInlineFontFamily($any($event.target).value)">
                @for (font of bookFontOptions; track font.value) {
                  <option [value]="font.value">{{ font.label.split(' — ')[0] }}</option>
                }
              </select>
              <select class="toolbar-select toolbar-size-select" aria-label="Tamanho da fonte" title="Tamanho da fonte (pt)" [value]="activeInlineFontSizePt()" (change)="applyInlineFontSize($any($event.target).value)">
                @for (sz of toolbarFontSizes; track sz) {
                  <option [value]="sz">{{ sz }} pt</option>
                }
              </select>
              <label class="toolbar-color-btn" title="Cor do texto selecionado" aria-label="Cor do texto">
                <span>A</span>
                <span class="toolbar-color-bar" [style.background]="activeInlineColor()"></span>
                <input type="color" aria-label="Selecionar cor do texto" [value]="activeInlineColor()" (input)="applyInlineTextColor($any($event.target).value)" />
              </label>
            </div>
            <span class="toolbar-divider" aria-hidden="true"></span>
            <div class="toolbar-group" role="group" aria-label="Formatação básica">
              @for (command of inlineCommands; track command.id) {
                <button type="button" [attr.aria-label]="command.label" [title]="command.label + ' (' + command.shortcut + ')'" [class.active]="isCommandActive(command.id)" (click)="runCommand(command.id)">{{ command.icon }}</button>
              }
            </div>
            <span class="toolbar-divider" aria-hidden="true"></span>
            <div class="toolbar-group" role="group" aria-label="Parágrafo, títulos e recuo">
              @for (command of structureCommands; track command.id) {
                <button type="button" [attr.aria-label]="command.label" [title]="command.label + ' (' + command.shortcut + ')'" [class.active]="isCommandActive(command.id)" (click)="runCommand(command.id)">{{ command.icon }}</button>
              }
              <select class="toolbar-select toolbar-spacing-select" aria-label="Entrelinha do parágrafo" title="Entrelinha do parágrafo" [value]="activeParagraphLineHeight()" (change)="applyParagraphLineHeight($any($event.target).value)">
                @for (lh of toolbarLineHeights; track lh) {
                  <option [value]="lh">↕ {{ lh }}</option>
                }
              </select>
              <select class="toolbar-select toolbar-spacing-select" aria-label="Espaço após parágrafo" title="Espaço após o parágrafo (pt)" [value]="activeParagraphGapRem()" (change)="applyParagraphSpacingGap($any($event.target).value)">
                @for (gap of toolbarParagraphGaps; track gap) {
                  <option [value]="gap">¶ {{ gap }} pt</option>
                }
              </select>
            </div>
            <span class="toolbar-divider" aria-hidden="true"></span>
            <div class="toolbar-group" role="group" aria-label="Alinhamento">
              @for (command of alignCommands; track command.id) {
                <button type="button" [attr.aria-label]="command.label" [title]="command.label + ' (' + command.shortcut + ')'" [class.active]="isCommandActive(command.id)" (click)="runCommand(command.id)">{{ command.icon }}</button>
              }
            </div>
            <span class="toolbar-divider" aria-hidden="true"></span>
            <div class="toolbar-group" role="group" aria-label="Alinhamento vertical">
              <button type="button" aria-label="Alinhar conteúdo no topo" title="Alinhamento vertical: Superior" [class.active]="activeVerticalAlignment() === 'top'" (click)="applyVerticalAlignment('top')">⤒</button>
              <button type="button" aria-label="Centralizar conteúdo verticalmente" title="Alinhamento vertical: Centralizado" [class.active]="activeVerticalAlignment() === 'center'" (click)="applyVerticalAlignment('center')">↕</button>
              <button type="button" aria-label="Alinhar conteúdo na base" title="Alinhamento vertical: Inferior" [class.active]="activeVerticalAlignment() === 'bottom'" (click)="applyVerticalAlignment('bottom')">⤓</button>
              <button type="button" aria-label="Justificar conteúdo verticalmente" title="Alinhamento vertical: Justificado" [class.active]="activeVerticalAlignment() === 'justify'" (click)="applyVerticalAlignment('justify')">⇳</button>
            </div>
            <span class="toolbar-divider" aria-hidden="true"></span>
            <div class="toolbar-group" role="group" aria-label="Inserção e limpeza">
              @for (command of insertCommands; track command.id) {
                <button type="button" [attr.data-testid]="command.id === 'emdash' ? 'insert-emdash-btn' : null" [attr.aria-label]="command.label" [title]="command.label + ' (' + command.shortcut + ')'" [class.active]="isCommandActive(command.id)" (click)="runCommand(command.id)">{{ command.icon }}</button>
              }
              <button type="button" aria-label="Colar sem formatação" title="Colar sem formatação (Ctrl+Shift+V)" (click)="pastePlainText()">
                <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M16 4h2a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2h2"/><rect x="8" y="2" width="8" height="4" rx="1"/></svg>
              </button>
              <button type="button" aria-label="Mostrar marcas de parágrafo e quebra de linha" title="Mostrar/ocultar marcas de parágrafo e quebra de linha (Ctrl+*)" [class.active]="showFormattingMarks()" (click)="toggleFormattingMarks()">¶</button>
              <button type="button" aria-label="Mostrar marcações de quebra de página" title="Mostrar/ocultar marcações de quebra de página" [class.active]="showBreakMarkers()" (click)="toggleBreakMarkers()">⊟</button>
            </div>
            <span class="toolbar-divider" aria-hidden="true"></span>
            <div class="toolbar-group" role="group" aria-label="Histórico">
              @for (command of historyCommands; track command.id) {
                <button type="button" [attr.aria-label]="command.label" [title]="command.label + ' (' + command.shortcut + ')'" [class.active]="isCommandActive(command.id)" (click)="runCommand(command.id)">{{ command.icon }}</button>
              }
            </div>
            <span class="toolbar-divider" aria-hidden="true"></span>
            <div class="toolbar-group review-toolbar-group" role="group" aria-label="Layout e modelos de página">
              <button type="button" [class.active]="layoutMenuOpen() || pageSettingsModalOpen()" aria-label="Layout" title="Layout, modelos, margens e quebras" (click)="toggleLayoutMenu($event)">Layout ▾</button>
              @if (layoutMenuOpen()) {
                <div class="review-menu layout-menu shadow" role="menu" aria-label="Opções de layout" [style.left.px]="layoutMenuPos().left" [style.top.px]="layoutMenuPos().top" [style.max-height.px]="layoutMenuPos().maxHeight">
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
                  <div class="layout-menu-label">Quebras</div>
                  <button type="button" role="menuitem" (click)="layoutMenuOpen.set(false); insertEditorialBreak('page')">Quebra de página (Ctrl+Enter)</button>
                  <button type="button" role="menuitem" (click)="layoutMenuOpen.set(false); insertEditorialBreak('next-page')">Quebra de seção — Próxima página</button>
                  <button type="button" role="menuitem" (click)="layoutMenuOpen.set(false); insertEditorialBreak('odd-page')">Quebra de seção — Página ímpar</button>
                  <button type="button" role="menuitem" (click)="layoutMenuOpen.set(false); insertEditorialBreak('even-page')">Quebra de seção — Página par</button>
                  <button type="button" role="menuitem" (click)="layoutMenuOpen.set(false); insertEditorialBreak('continuous')">Quebra de seção — Contínua</button>
                </div>
              }
            </div>
            <span class="toolbar-divider" aria-hidden="true"></span>
            <div class="toolbar-group review-toolbar-group" role="group" aria-label="Revisão ortográfica e gramatical">
              <button type="button" [class.active]="reviewMenuOpen() || contextTab() === 'review'" aria-label="Revisão ortográfica e gramatical" title="Revisão ortográfica e gramatical (F7)" (click)="reviewMenuOpen.set(!reviewMenuOpen()); layoutMenuOpen.set(false)">Abc✓</button>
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
            <span>Rascunho</span>
            <div class="zoom-control" role="group" aria-label="Zoom da página">
              <button type="button" aria-label="Diminuir zoom" title="Diminuir zoom" [disabled]="zoomPercent() <= 50" (click)="zoomOut()">−</button>
              <button type="button" class="zoom-value" aria-label="Redefinir zoom para 100%" title="Redefinir zoom (100%)" (click)="resetZoom()">{{ zoomPercent() }}%</button>
              <button type="button" aria-label="Aumentar zoom" title="Aumentar zoom" [disabled]="zoomPercent() >= 200" (click)="zoomIn()">+</button>
            </div>
          </footer>
        </section>

        @if (contextPanelOpen()) {
          <aside class="manuscript-context" aria-label="Painel contextual">
            <p class="eyebrow">CONTEXTO DO CAPÍTULO</p>
            <h3>Informações</h3>
            <div class="tabs-scroll-row">
              <button type="button" class="tabs-scroll-arrow" aria-label="Rolar abas para a esquerda" (click)="scrollTabs(contextTabsEl, -110)">‹</button>
              <div #contextTabsEl class="context-tabs" role="tablist" (wheel)="onTabsWheel($event)">
                <button type="button" role="tab" [attr.aria-selected]="contextTab() === 'notes'" [class.active]="contextTab() === 'notes'" (click)="contextTab.set('notes')">Notas</button>
                <button type="button" role="tab" [attr.aria-selected]="contextTab() === 'review'" [class.active]="contextTab() === 'review'" (click)="contextTab.set('review')">Revisão @if (totalReviewCount() > 0) { ({{ totalReviewCount() }}) }</button>
                <button type="button" role="tab" [attr.aria-selected]="contextTab() === 'refs'" [class.active]="contextTab() === 'refs'" (click)="contextTab.set('refs')">Referências</button>
                <button type="button" role="tab" [attr.aria-selected]="contextTab() === 'ai'" [class.active]="contextTab() === 'ai'" (click)="contextTab.set('ai')">IA</button>
              </div>
              <button type="button" class="tabs-scroll-arrow" aria-label="Rolar abas para a direita" (click)="scrollTabs(contextTabsEl, 110)">›</button>
            </div>
            @if (contextTab() === 'notes') {
              <div class="context-body">
                <label for="chapter-private-notes">Notas privadas do capítulo</label>
                <textarea id="chapter-private-notes" class="form-control context-notes" [disabled]="!selectedChapter()" [value]="chapterNotes()" (input)="updateChapterNotes($any($event.target).value)" placeholder="Anote ideias sem alterar o manuscrito"></textarea>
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
                    <button type="button" [class.active]="reviewFilter() === 'all'" (click)="reviewFilter.set('all')">Todas ({{ allMatchesForFilter().length }})</button>
                    <button type="button" [class.active]="reviewFilter() === 'spell'" (click)="reviewFilter.set('spell')">Ortografia ({{ countByCategory('spell') }})</button>
                    <button type="button" [class.active]="reviewFilter() === 'grammar'" (click)="reviewFilter.set('grammar')">Gramática ({{ countByCategory('grammar') }})</button>
                    <button type="button" [class.active]="reviewFilter() === 'style'" (click)="reviewFilter.set('style')">Estilo ({{ countByCategory('style') }})</button>
                  </div>
                  <button type="button" class="tabs-scroll-arrow" aria-label="Rolar filtros para a direita" (click)="scrollTabs(reviewFiltersEl, 110)">›</button>
                </div>
                @if (reviewLoading()) {
                  <p class="context-muted" role="status">Analisando texto...</p>
                } @else if (visibleReviewMatches().length === 0) {
                  <p class="context-muted">Nenhuma ocorrência encontrada.</p>
                } @else {
                  <div class="review-list">
                    @for (m of visibleReviewMatches(); track m.id) {
                      <article class="review-card" [class]="'review-card review-card-' + m.category">
                        <div class="review-card-head">
                          <span class="review-badge">{{ categoryLabel(m.category) }}</span>
                          @if (m.chapterTitle) { <small>{{ m.chapterTitle }}</small> }
                        </div>
                        <button type="button" class="review-word" (click)="focusMatch(m)">{{ m.matchedText || '(trecho)' }}</button>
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
              <div class="context-body">
                <p class="context-muted">Personagens, locais e fontes vinculadas ao capítulo aparecerão aqui após a integração com os catálogos.</p>
              </div>
            } @else {
              <div class="context-body">
                <p class="context-muted">Assistência editorial sob curadoria do autor. Nenhuma sugestão altera o manuscrito automaticamente.</p>
              </div>
            }
          </aside>
        }
      </section>
    }

    @if (importModalOpen()) {
      <div class="app-modal-backdrop" role="presentation" (click)="closeImportModal()">
        <section class="app-modal import-modal" role="dialog" aria-modal="true" aria-labelledby="import-work-title" (click)="$event.stopPropagation()">
          <button class="modal-close" type="button" aria-label="Fechar" (click)="closeImportModal()">×</button>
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
          <button class="modal-close" type="button" aria-label="Fechar" (click)="closeDuplicateWorkModal()">×</button>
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
          <button class="modal-close" type="button" aria-label="Fechar" (click)="closeDeleteChapterModal()">×</button>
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

    @if (deleteWorkTarget(); as target) {
      <div class="app-modal-backdrop" role="presentation" (click)="closeDeleteWorkModal()">
        <section class="app-modal" role="dialog" aria-modal="true" aria-labelledby="delete-work-modal-title" (click)="$event.stopPropagation()">
          <button class="modal-close" type="button" aria-label="Fechar" (click)="closeDeleteWorkModal()">×</button>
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
          <button class="modal-close" type="button" aria-label="Fechar" (click)="closeCreateWorkModal()">×</button>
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
          <button class="modal-close" type="button" aria-label="Fechar" (click)="closeSectionModal()">×</button>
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
          <button class="modal-close" type="button" aria-label="Fechar" (click)="shortcutsOpen.set(false)">×</button>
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
          <button class="modal-close" type="button" aria-label="Fechar" (click)="closeFootnoteModal()">×</button>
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
          <button class="modal-close" type="button" aria-label="Fechar" (click)="exportModalOpen.set(false)">×</button>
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
          <button class="modal-close" type="button" aria-label="Fechar" (click)="pageSettingsModalOpen.set(false)">×</button>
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
          <button class="modal-close" type="button" aria-label="Fechar" (click)="dictionariesModalOpen.set(false)">×</button>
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
          <button class="modal-close" type="button" aria-label="Fechar" (click)="reviewSettingsModalOpen.set(false)">×</button>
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
  protected readonly paperHost = viewChild<ElementRef<HTMLElement>>('paperHost');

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
  protected readonly contextTab = signal<'notes' | 'review' | 'refs' | 'ai'>('notes');
  protected readonly chapterNotes = signal('');

  protected readonly reviewMenuOpen = signal(false);
  protected readonly reviewAvailable = signal(true);
  protected readonly reviewLoading = signal(false);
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
    const list: ReviewMatch[] = job && job.results.length > 0
      ? job.results.flatMap((ch) => ch.matches.map((m) => ({ ...m, chapterId: ch.chapterId, chapterTitle: ch.chapterTitle })))
      : this.chapterMatches();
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
  protected readonly recoveredDraftNotice = signal('');
  protected readonly shortcutsOpen = signal(false);
  protected readonly wordCount = signal(0);
  protected readonly characterCount = signal(0);
  protected readonly pageCount = signal(1);
  protected readonly pageNumbers = computed(() => Array.from({ length: this.pageCount() }, (_, i) => i + 1));
  protected readonly editingChapterTitle = signal(false);
  protected readonly chapterTitleDraft = signal('');
  private readonly chapterTitleInput = viewChild<ElementRef<HTMLInputElement>>('chapterTitleInput');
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
  protected readonly showBreakMarkers = signal(true);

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
    { id: 'bold', label: 'Negrito', shortcut: 'Ctrl+N', icon: 'B', run: () => this.editorChain()?.toggleBold().run() },
    { id: 'italic', label: 'Itálico', shortcut: 'Ctrl+I', icon: 'I', run: () => this.editorChain()?.toggleItalic().run() },
    { id: 'underline', label: 'Sublinhado', shortcut: 'Ctrl+U', icon: 'U', run: () => this.editorChain()?.toggleUnderline().run() },
    { id: 'save', label: 'Salvar', shortcut: 'Ctrl+S', icon: 'Salvar', run: () => this.saveNow() },
    { id: 'paragraph', label: 'Parágrafo', shortcut: 'Ctrl+0', icon: '¶', run: () => this.editorChain()?.setParagraph().run() },
    { id: 'heading1', label: 'Título 1', shortcut: 'Ctrl+Alt+1', icon: 'H1', run: () => this.editorChain()?.toggleHeading({ level: 1 }).run() },
    { id: 'heading2', label: 'Título 2', shortcut: 'Ctrl+Alt+2', icon: 'H2', run: () => this.editorChain()?.toggleHeading({ level: 2 }).run() },
    { id: 'heading3', label: 'Título 3', shortcut: 'Ctrl+Alt+3', icon: 'H3', run: () => this.editorChain()?.toggleHeading({ level: 3 }).run() },
    { id: 'indentFirstLine', label: 'Recuo na primeira linha', shortcut: 'Ctrl+M', icon: '↦¶', run: () => this.editorChain()?.updateAttributes('paragraph', { indent: true }).run() },
    { id: 'noIndent', label: 'Sem recuo', shortcut: 'Ctrl+Shift+M', icon: '¶̸', run: () => this.editorChain()?.updateAttributes('paragraph', { indent: false }).run() },
    { id: 'alignLeft', label: 'Alinhar à esquerda', shortcut: 'Ctrl+L', icon: '≡←', run: () => this.editorChain()?.setTextAlign('left').run() },
    { id: 'alignCenter', label: 'Centralizar', shortcut: 'Ctrl+E', icon: '≡', run: () => this.editorChain()?.setTextAlign('center').run() },
    { id: 'alignRight', label: 'Alinhar à direita', shortcut: 'Ctrl+R', icon: '≡→', run: () => this.editorChain()?.setTextAlign('right').run() },
    { id: 'alignJustify', label: 'Justificar', shortcut: 'Ctrl+J', icon: '☷', run: () => this.editorChain()?.setTextAlign('justify').run() },
    { id: 'emdash', label: 'Inserir travessão', shortcut: 'Shift+Alt+- / Ctrl+Alt+-', icon: '—', run: () => this.editorChain()?.insertContent('—').run() },
    { id: 'lineBreak', label: 'Quebra de linha', shortcut: 'Shift+Enter', icon: '↵', run: () => this.editorChain()?.setHardBreak().run() },
    { id: 'pageBreak', label: 'Quebra de página', shortcut: 'Ctrl+Enter', icon: '↳', run: () => this.insertEditorialBreak('page') },
    { id: 'footnote', label: 'Nota de rodapé', shortcut: 'Ctrl+Alt+F', icon: '†', run: () => this.openFootnoteModal() },
    { id: 'clearFormatting', label: 'Limpar formatação', shortcut: 'Ctrl+Espaço', icon: 'Tx', run: () => this.editorChain()?.unsetAllMarks().clearNodes().run() },
    { id: 'undo', label: 'Desfazer', shortcut: 'Ctrl+Z', icon: '↶', run: () => this.editorChain()?.undo().run() },
    { id: 'redo', label: 'Refazer', shortcut: 'Ctrl+Y', icon: '↷', run: () => this.editorChain()?.redo().run() },
  ];

  protected readonly toolbarCommands = this.editorCommands.filter((c) => c.id !== 'save');
  protected readonly inlineCommands = this.editorCommands.filter((c) => ['bold', 'italic', 'underline'].includes(c.id));
  protected readonly structureCommands = this.editorCommands.filter((c) => ['paragraph', 'heading1', 'heading2', 'heading3', 'indentFirstLine', 'noIndent'].includes(c.id));
  protected readonly alignCommands = this.editorCommands.filter((c) => ['alignLeft', 'alignCenter', 'alignRight', 'alignJustify'].includes(c.id));
  protected readonly insertCommands = this.editorCommands.filter((c) => ['emdash', 'lineBreak', 'pageBreak', 'footnote', 'clearFormatting'].includes(c.id));
  protected readonly historyCommands = this.editorCommands.filter((c) => ['undo', 'redo'].includes(c.id));

  constructor() {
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
                this.fetchOutline(ms.id, true);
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
    this.editingChapterTitle.set(false);
    this.selectedPartId.set(part?.id ?? null);
    this.selectedPartName.set(part?.title ?? null);
    this.selectedChapter.set(chapter);
    this.recoveredDraftNotice.set('');
    this.saveStatus.set('Pronto');
    this.loadChapterNotes(chapter.id);

    this.http.get<SceneContentResponse>(`/api/sections/${chapter.id}/content`).subscribe({
      next: (res) => {
        this.editorVersion.set(res.version || chapter.version || 1);
        const subject = this.state.userSubject();
        if (subject) {
          void loadLocalDraft(subject, chapter.id).then((draft) => {
            if (draft && draft.subject === subject && this.selectedChapter()?.id === chapter.id) {
              this.setEditorTextAndCounts(draft.text, this.textToDocument(draft.text));
              this.recoveredDraftNotice.set('Rascunho local recuperado do navegador.');
              if (this.reviewPrefs().autoReview) this.scheduleAutoReview();
            } else if (this.selectedChapter()?.id === chapter.id) {
              this.setEditorContentFromJson(res.content);
              if (this.reviewPrefs().autoReview) this.scheduleAutoReview();
            }
          });
        } else {
          this.setEditorContentFromJson(res.content);
          if (this.reviewPrefs().autoReview) this.scheduleAutoReview();
        }
      },
      error: () => {
        this.editorVersion.set(chapter.version || 1);
        this.setEditorTextAndCounts('', this.textToDocument(''));
      },
    });
  }

  private wasTreeOpenBeforeFocus = true;
  private wasContextOpenBeforeFocus = true;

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
    const entering = !this.state.focusMode();
    if (entering) {
      this.wasTreeOpenBeforeFocus = this.treePanelOpen();
      this.wasContextOpenBeforeFocus = this.contextPanelOpen();
      this.treePanelOpen.set(false);
      this.contextPanelOpen.set(false);
    } else {
      this.treePanelOpen.set(this.wasTreeOpenBeforeFocus);
      this.contextPanelOpen.set(this.wasContextOpenBeforeFocus);
    }
    this.state.toggleFocusMode();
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
    if (id === 'bold' || id === 'italic' || id === 'underline') return this.editor.isActive(id);
    if (id === 'indentFirstLine') return this.editor.isActive('paragraph') && this.editor.getAttributes('paragraph')['indent'] !== false;
    if (id === 'noIndent') return this.editor.isActive('paragraph') && this.editor.getAttributes('paragraph')['indent'] === false;
    if (id.startsWith('heading')) return this.editor.isActive('heading', { level: Number(id.slice(-1)) });
    return false;
  }

  protected saveNow(): void {
    const chapter = this.selectedChapter();
    if (!chapter) return;
    if (this.autosaveTimer) clearTimeout(this.autosaveTimer);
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
        IndentedParagraph,
        InlineTextStyleMark,
        FootnoteNode,
        EditorialBreakNode,
        PaginationExtension,
        ReviewHighlightExtension,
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
      onUpdate: ({ editor }) => {
        this.refreshFootnotes();
        this.onEditorInput(editor.getText());
      },
    });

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
    if (event.getModifierState('AltGraph')) return false;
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
    this.reviewMenuOpen.set(false);
    if (next && typeof window !== 'undefined') {
      const btn = event.currentTarget as HTMLElement | null;
      if (btn) {
        const rect = btn.getBoundingClientRect();
        const top = rect.bottom + 4;
        this.layoutMenuPos.set({
          left: Math.max(8, Math.min(rect.left, window.innerWidth - 284)),
          top,
          maxHeight: Math.min(340, Math.max(180, window.innerHeight - top - 32)),
        });
      }
    }
    this.layoutMenuOpen.set(next);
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
      if (!text) return;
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
    } catch {
      this.recoveredDraftNotice.set('Permita o acesso à área de transferência ou use Ctrl+Shift+V para colar sem formatação.');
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
    this.downloadExport(this.exportFormatDraft(), this.resolveExportSectionIds());
  }

  protected downloadExport(format: 'docx' | 'pdf' | 'epub' | 'markdown', sectionIds?: string[]): void {
    const msId = this.manuscriptId();
    if (!msId || this.exporting()) return;
    this.exporting.set(true);
    this.state.getTechnicalSession().subscribe({
      next: (session) => {
        this.layoutService.exportManuscript(format, msId, session.csrfToken, sectionIds).subscribe({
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
    this.updateCounts(text);
    if (this.reviewPrefs().autoReview) {
      this.scheduleAutoReview();
    }
    const subject = this.state.userSubject();
    const chapterId = this.selectedChapter()?.id;
    if (subject && chapterId) {
      void saveLocalDraft(subject, chapterId, text);
    }
    if (this.autosaveTimer) {
      clearTimeout(this.autosaveTimer);
    }
    if (!chapterId) return;
    this.saveStatus.set('Salvando...');
    this.autosaveTimer = setTimeout(() => this.flushAutosave(chapterId, text), 350);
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
          this.saveStatus.set('Salvo');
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
        this.chapterMatches.set(mapped);
        const currentJob = this.fullReviewJob();
        if (!openPanel && currentJob && currentJob.results) {
          const updatedResults = currentJob.results.map((entry) =>
            entry.chapterId === chapterId ? { ...entry, matches: mapped } : entry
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
}
