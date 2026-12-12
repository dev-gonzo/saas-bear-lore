import { HttpClient } from '@angular/common/http';
import { Injectable, inject } from '@angular/core';
import { Observable, switchMap } from 'rxjs';
import { AppStateService } from './app-state.service';

export type ReviewCategory = 'spell' | 'grammar' | 'style';

export interface ReviewMatch {
  id: string;
  message: string;
  shortMessage: string;
  offset: number;
  length: number;
  matchedText: string;
  replacements: string[];
  ruleId: string;
  ruleCategory: string;
  category: ReviewCategory;
  paragraph?: number;
  from?: number;
  to?: number;
  chapterId?: string;
  chapterTitle?: string;
}

export interface ReviewCheckResponse {
  available: boolean;
  language: string;
  matches: ReviewMatch[];
}

export interface StyleEditorialReport {
  state: string;
  interventionNeed: string;
  formulaicPresence: string;
  voiceConsistency: string;
  rhythm: string;
  atmosphere: string;
  tension: string;
  specificity: string;
  paragraphsAnalyzed: number;
  paragraphsWithoutIntervention: number;
  paragraphsWithIntervention: number;
  counts: {
    high: number;
    medium: number;
    low: number;
    technical: number;
    tense: number;
    clarity: number;
    repetitionRedundancy: number;
    formulaicPatterns: number;
    rhythmStructure: number;
    dialogue: number;
    editorialOpportunities: number;
  };
  diagnosis: string[];
  strengths: string[];
  weaknesses: string[];
  preserve: string[];
}

export interface StyleReviewPattern {
  name: string;
  count: number;
  paragraphs: number[];
  intensity: string;
  effect: string;
}

export interface StyleReviewResponse extends ReviewCheckResponse {
  model?: string;
  report: StyleEditorialReport;
  patterns: StyleReviewPattern[];
}

export interface DictionaryTerm {
  id: string;
  term: string;
  createdAt?: string;
}

export interface ReviewPreferences {
  language: string;
  autoReview: boolean;
  disabledRules: string[];
}

export interface ManuscriptReviewJob {
  id: string;
  workId: string;
  language: string;
  status: 'QUEUED' | 'RUNNING' | 'COMPLETED' | 'CANCELLED' | 'FAILED';
  totalChapters: number;
  processedChapters: number;
  results: Array<{ chapterId: string; chapterTitle: string; matches: ReviewMatch[] }>;
  errorMessage?: string;
}

@Injectable({ providedIn: 'root' })
export class ReviewService {
  private readonly http = inject(HttpClient);
  private readonly state = inject(AppStateService);

  checkText(workId: string, text: string, language: string): Observable<ReviewCheckResponse> {
    return this.state.getTechnicalSession().pipe(
      switchMap((session) =>
        this.http.post<ReviewCheckResponse>(
          `/api/works/${workId}/review/check`,
          { text, language },
          { headers: { 'X-CSRF-Token': session.csrfToken } },
        ),
      ),
    );
  }

  checkStyle(workId: string, text: string, language: string): Observable<StyleReviewResponse> {
    return this.state.getTechnicalSession().pipe(
      switchMap((session) =>
        this.http.post<StyleReviewResponse>(
          `/api/works/${workId}/review/style-check`,
          { text, language },
          { headers: { 'X-CSRF-Token': session.csrfToken } },
        ),
      ),
    );
  }

  getPreferences(workId: string): Observable<ReviewPreferences> {
    return this.http.get<ReviewPreferences>(`/api/works/${workId}/review/preferences`);
  }

  savePreferences(workId: string, prefs: ReviewPreferences): Observable<ReviewPreferences> {
    return this.state.getTechnicalSession().pipe(
      switchMap((session) =>
        this.http.put<ReviewPreferences>(
          `/api/works/${workId}/review/preferences`,
          prefs,
          { headers: { 'X-CSRF-Token': session.csrfToken } },
        ),
      ),
    );
  }

  listPersonalDictionary(): Observable<{ items: DictionaryTerm[] }> {
    return this.http.get<{ items: DictionaryTerm[] }>('/api/review/dictionaries/personal');
  }

  addPersonalTerm(term: string): Observable<DictionaryTerm> {
    return this.state.getTechnicalSession().pipe(
      switchMap((session) =>
        this.http.post<DictionaryTerm>(
          '/api/review/dictionaries/personal',
          { term },
          { headers: { 'X-CSRF-Token': session.csrfToken } },
        ),
      ),
    );
  }

  removePersonalTerm(termId: string): Observable<void> {
    return this.state.getTechnicalSession().pipe(
      switchMap((session) =>
        this.http.delete<void>(`/api/review/dictionaries/personal/${termId}`, {
          headers: { 'X-CSRF-Token': session.csrfToken },
        }),
      ),
    );
  }

  listWorkDictionary(workId: string): Observable<{ items: DictionaryTerm[] }> {
    return this.http.get<{ items: DictionaryTerm[] }>(`/api/works/${workId}/review/dictionary`);
  }

  addWorkTerm(workId: string, term: string): Observable<DictionaryTerm> {
    return this.state.getTechnicalSession().pipe(
      switchMap((session) =>
        this.http.post<DictionaryTerm>(
          `/api/works/${workId}/review/dictionary`,
          { term },
          { headers: { 'X-CSRF-Token': session.csrfToken } },
        ),
      ),
    );
  }

  removeWorkTerm(workId: string, termId: string): Observable<void> {
    return this.state.getTechnicalSession().pipe(
      switchMap((session) =>
        this.http.delete<void>(`/api/works/${workId}/review/dictionary/${termId}`, {
          headers: { 'X-CSRF-Token': session.csrfToken },
        }),
      ),
    );
  }

  startFullReviewJob(workId: string, language: string): Observable<ManuscriptReviewJob> {
    return this.state.getTechnicalSession().pipe(
      switchMap((session) =>
        this.http.post<ManuscriptReviewJob>(
          `/api/works/${workId}/review/jobs`,
          { language },
          { headers: { 'X-CSRF-Token': session.csrfToken } },
        ),
      ),
    );
  }

  getFullReviewJob(workId: string, jobId: string): Observable<ManuscriptReviewJob> {
    return this.http.get<ManuscriptReviewJob>(`/api/works/${workId}/review/jobs/${jobId}`);
  }

  cancelFullReviewJob(workId: string, jobId: string): Observable<{ id: string; status: string }> {
    return this.state.getTechnicalSession().pipe(
      switchMap((session) =>
        this.http.post<{ id: string; status: string }>(
          `/api/works/${workId}/review/jobs/${jobId}/cancel`,
          {},
          { headers: { 'X-CSRF-Token': session.csrfToken } },
        ),
      ),
    );
  }
}
