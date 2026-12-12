import { HttpClient } from '@angular/common/http';
import { Injectable, inject } from '@angular/core';
import { Observable } from 'rxjs';
import { AppStateService } from './app-state.service';

export type VerticalAlignment = 'top' | 'center' | 'bottom' | 'justify';
export type PageOrientation = 'portrait' | 'landscape';
export type BreakType = 'page' | 'continuous' | 'next-page' | 'odd-page' | 'even-page';
export type LayoutScope = 'current-page' | 'current-section' | 'current-chapter' | 'all-chapters' | 'manuscript';
export type ChapterOpeningMode = 'same-page' | 'title-page' | 'no-title';

export interface PageLayout {
  verticalAlignment: VerticalAlignment;
  orientation: PageOrientation;
  pageSize: {
    widthMm: number;
    heightMm: number;
  };
  margins: {
    top: number;
    bottom: number;
    left: number;
    right: number;
    mirrored: boolean;
  };
  headerVisible: boolean;
  footerVisible: boolean;
  pageNumberVisible: boolean;
  restartPageNumbering: boolean;
  startPageNumber?: number;
  headerFooter?: Record<string, unknown>;
}

export interface ChapterOpeningConfig {
  mode: ChapterOpeningMode;
  showNumber: boolean;
  showTitle: boolean;
  showOrnament: boolean;
  startOnOddPage: boolean;
  templateId?: string;
}

export interface EditorialTemplate {
  id: string;
  name: string;
  category: string;
  layout: PageLayout;
  defaultAlignment: 'left' | 'center' | 'right' | 'justify';
  isSystem: boolean;
}

export interface ManuscriptLayoutResponse {
  manuscriptId: string;
  defaultLayout: PageLayout;
  chapterOpening: ChapterOpeningConfig;
}

export const DEFAULT_PAGE_LAYOUT: PageLayout = {
  verticalAlignment: 'top',
  orientation: 'portrait',
  pageSize: { widthMm: 140, heightMm: 210 },
  margins: { top: 20, bottom: 20, left: 20, right: 18, mirrored: false },
  headerVisible: true,
  footerVisible: true,
  pageNumberVisible: true,
  restartPageNumbering: false,
  startPageNumber: 1,
};

export const DEFAULT_CHAPTER_OPENING: ChapterOpeningConfig = {
  mode: 'same-page',
  showNumber: true,
  showTitle: true,
  showOrnament: false,
  startOnOddPage: false,
  templateId: 'sys-chapter-title',
};

export function clonePageLayout(l: PageLayout): PageLayout {
  return {
    ...l,
    pageSize: { ...l.pageSize },
    margins: { ...l.margins },
  };
}

export function validateLayoutMargins(l: PageLayout): boolean {
  let w = l.pageSize.widthMm;
  let h = l.pageSize.heightMm;
  if (l.orientation === 'landscape' && w < h) {
    [w, h] = [h, w];
  }
  if (w < 80 || h < 80 || w > 500 || h > 500) return false;
  if (l.margins.top < 0 || l.margins.bottom < 0 || l.margins.left < 0 || l.margins.right < 0) return false;
  if (l.margins.top + l.margins.bottom >= h - 25) return false;
  if (l.margins.left + l.margins.right >= w - 25) return false;
  return true;
}

@Injectable({ providedIn: 'root' })
export class LayoutService {
  private readonly http = inject(HttpClient);
  private readonly state = inject(AppStateService);

  getManuscriptLayout(manuscriptId: string): Observable<ManuscriptLayoutResponse> {
    return this.http.get<ManuscriptLayoutResponse>(`/api/manuscripts/${manuscriptId}/layout`);
  }

  saveManuscriptLayout(
    manuscriptId: string,
    payload: { defaultLayout?: PageLayout; chapterOpening?: ChapterOpeningConfig },
    csrfToken: string
  ): Observable<ManuscriptLayoutResponse> {
    return this.http.put<ManuscriptLayoutResponse>(`/api/manuscripts/${manuscriptId}/layout`, payload, {
      headers: { 'X-CSRF-Token': csrfToken },
    });
  }

  saveChapterOpening(
    sectionId: string,
    opening: ChapterOpeningConfig,
    csrfToken: string
  ): Observable<{ sectionId: string; chapterOpening: ChapterOpeningConfig }> {
    return this.http.patch<{ sectionId: string; chapterOpening: ChapterOpeningConfig }>(
      `/api/sections/${sectionId}/opening`,
      opening,
      { headers: { 'X-CSRF-Token': csrfToken } }
    );
  }

  listTemplates(): Observable<{ items: EditorialTemplate[] }> {
    return this.http.get<{ items: EditorialTemplate[] }>('/api/editorial-templates');
  }

  createTemplate(
    payload: { name: string; category?: string; workId?: string; layout: PageLayout; defaultAlignment?: string },
    csrfToken: string
  ): Observable<EditorialTemplate> {
    return this.http.post<EditorialTemplate>('/api/editorial-templates', payload, {
      headers: { 'X-CSRF-Token': csrfToken },
    });
  }

  updateTemplate(
    templateId: string,
    payload: { name?: string; layout?: PageLayout; defaultAlignment?: string },
    csrfToken: string
  ): Observable<EditorialTemplate> {
    return this.http.patch<EditorialTemplate>(`/api/editorial-templates/${templateId}`, payload, {
      headers: { 'X-CSRF-Token': csrfToken },
    });
  }

  deleteTemplate(templateId: string, csrfToken: string): Observable<void> {
    return this.http.delete<void>(`/api/editorial-templates/${templateId}`, {
      headers: { 'X-CSRF-Token': csrfToken },
    });
  }

  exportManuscript(
    format: 'docx' | 'pdf' | 'epub' | 'markdown',
    manuscriptId: string,
    csrfToken: string,
    sectionIds?: string[],
    exportScope?: string
  ): Observable<{ format: string; contentBase64?: string; content?: string; sizeBytes?: number }> {
    const payload: { manuscriptId: string; sectionIds?: string[]; exportScope?: string } = { manuscriptId };
    if (sectionIds && sectionIds.length > 0) {
      payload.sectionIds = sectionIds;
    }
    if (exportScope) payload.exportScope = exportScope;
    return this.http.post<{ format: string; contentBase64?: string; content?: string; sizeBytes?: number }>(
      `/api/exports/${format}`,
      payload,
      { headers: { 'X-CSRF-Token': csrfToken } }
    );
  }
}
