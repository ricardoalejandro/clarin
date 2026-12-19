"use client";

import { useState, useEffect, useRef, useCallback } from 'react';
import { useParams, useSearchParams } from 'next/navigation';
import {
  ChevronDown, ChevronUp, Check, Star, Upload, Loader2,
  ArrowRight, AlertCircle
} from 'lucide-react';
import { buildSurveySessionEvent, surveySessionRequestHeaders, surveySessionStorageKey, type SurveySessionPhase } from '@/lib/surveySession';
import { clearSurveyDraft, loadSurveyDraft, saveSurveyDraft, surveyDraftKey } from '@/lib/surveyDraft';
import { surveyChoices, surveyRoute, validatePublicAnswer } from '@/lib/surveyPublicFlow';
import OperationalDatePicker from '@/components/operational-date/OperationalDatePicker';
import { useOperationalDateFields } from '@/components/operational-date/useOperationalDateFields';
import type { OperationalDateDraftState } from '@/components/operational-date/operationalDateInput';

interface SurveyBranding {
  logo_url?: string;
  logo_size?: 'sm' | 'md' | 'lg';
  bg_color?: string;
  accent_color?: string;
  bg_image_url?: string;
  bg_position?: 'top' | 'center' | 'bottom';
  font_family?: string;
  title_size?: string;
  text_color?: string;
  button_style?: string;
  bg_overlay?: string;
  question_align?: string;
}

interface SurveyData {
  id: string; name: string; description: string; slug: string; status: string;
  welcome_title: string; welcome_description: string;
  thank_you_title: string; thank_you_message: string; thank_you_redirect_url: string;
  branding: SurveyBranding;
}

interface QuestionConfig {
  options?: string[]; max_rating?: number; likert_scale?: number;
  likert_min?: string; likert_max?: string; placeholder?: string; max_size_mb?: number;
}

interface LogicRule {
  value: string; operator?: string; jump_to: string;
}

interface Question {
  id: string; type: string; title: string; description: string;
  required: boolean; config: QuestionConfig; logic_rules: LogicRule[];
}

function safeSurveyRedirect(raw: string): string {
  try {
    const target = new URL(raw);
    if ((target.protocol !== 'http:' && target.protocol !== 'https:') || !target.hostname || target.username || target.password) {
      return '';
    }
    return target.href;
  } catch {
    return '';
  }
}

export default function PublicFormPage() {
  const params = useParams();
  const searchParams = useSearchParams();
  const slug = params.slug as string;
  const recipientToken = searchParams.get('recipient') || '';

  return <SurveyForm key={JSON.stringify([slug, recipientToken])} slug={slug} recipientToken={recipientToken} />;
}

function SurveyForm({ slug, recipientToken }: { slug: string; recipientToken: string }) {
  const [survey, setSurvey] = useState<SurveyData | null>(null);
  const [questions, setQuestions] = useState<Question[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');

  // -1 = welcome, 0..n-1 = questions, n = thank you
  const [step, setStep] = useState(-1);
  const [answers, setAnswers] = useState<Record<string, string>>({});
  const dateAnswers = useOperationalDateFields();
  const answerValue = useCallback((question: Question) => question.type === 'date'
    ? dateAnswers.value(question.id, answers[question.id] || '') : answers[question.id] || '', [answers, dateAnswers.value]);
  const draftKey = useRef('');
  const [remember, setRemember] = useState(false);
  const [draftWarning, setDraftWarning] = useState(false);
  const [recovered, setRecovered] = useState(false);
  const [fileUploadIds, setFileUploadIds] = useState<Record<string, string>>({});
  const [navigationHistory, setNavigationHistory] = useState<number[]>([]);
  const [submitting, setSubmitting] = useState(false);
  const [submitted, setSubmitted] = useState(false);
  const [validationError, setValidationError] = useState('');
  const [uploading, setUploading] = useState(false);
  const [closeBlocked, setCloseBlocked] = useState(false);

  const containerRef = useRef<HTMLDivElement>(null);
  const flowEpochRef = useRef(0);
  const submitInFlightRef = useRef(false);
  const submitAbortRef = useRef<AbortController | null>(null);
  const startedAtRef = useRef('');
  const respondentTokenRef = useRef('');
  const sessionStartedRef = useRef(false);
  const telemetryControllersRef = useRef<Set<AbortController>>(new Set());

  const trackSession = useCallback((phase: SurveySessionPhase, questionId?: string) => {
    const respondentToken = respondentTokenRef.current;
    if (!respondentToken) return;
    const controller = new AbortController();
    telemetryControllersRef.current.add(controller);
    void fetch(`/api/public/surveys/${encodeURIComponent(slug)}/session`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' }, signal: controller.signal,
      body: JSON.stringify(buildSurveySessionEvent(respondentToken, recipientToken, phase, questionId)),
    }).catch(() => undefined).finally(() => telemetryControllersRef.current.delete(controller));
  }, [recipientToken, slug]);

  const ensureSessionStarted = useCallback(() => {
    if (sessionStartedRef.current) return;
    sessionStartedRef.current = true;
    trackSession('started');
  }, [trackSession]);

  useEffect(() => {
    const epoch = flowEpochRef.current + 1;
    flowEpochRef.current = epoch;
    const controller = new AbortController();
    submitAbortRef.current?.abort();
    submitAbortRef.current = null;
    submitInFlightRef.current = false;

    setSurvey(null);
    setQuestions([]);
    setLoading(true);
    setError('');
    setStep(-1);
    setAnswers({});
    dateAnswers.reset();
    setRemember(false);
    setRecovered(false);
    setFileUploadIds({});
    setNavigationHistory([]);
    setSubmitting(false);
    setSubmitted(false);
    setValidationError('');
    setUploading(false);
    setCloseBlocked(false);
    startedAtRef.current = new Date().toISOString();
    sessionStartedRef.current = false;
    const storageKey = surveySessionStorageKey(slug, recipientToken);
    respondentTokenRef.current = crypto.randomUUID();
    try {
      const storedToken = window.sessionStorage.getItem(storageKey);
      respondentTokenRef.current = storedToken || respondentTokenRef.current;
      if (!storedToken) window.sessionStorage.setItem(storageKey, respondentTokenRef.current);
    } catch {
      // Storage can be unavailable in strict privacy contexts. Tracking remains
      // best-effort and must never prevent the survey itself from loading.
    }

    const loadSurvey = async () => {
      try {
        const key = await surveyDraftKey(slug, recipientToken);
        if (controller.signal.aborted) return;
        draftKey.current = key;
        const draft = loadSurveyDraft(key);
        if (draft) respondentTokenRef.current = draft.token;
        const query = recipientToken ? `?recipient=${encodeURIComponent(recipientToken)}` : '';
        const res = await fetch(`/api/public/surveys/${encodeURIComponent(slug)}${query}`, {
          signal: controller.signal,
          headers: surveySessionRequestHeaders(respondentTokenRef.current),
        });
        if (controller.signal.aborted || flowEpochRef.current !== epoch) return;
        if (!res.ok) {
          if (res.status === 410) {
            const payload = await res.json().catch(() => null) as { code?: string } | null;
            setError(payload?.code === 'survey_archived'
              ? 'Esta encuesta fue archivada y ya no recibe respuestas.'
              : payload?.code === 'survey_link_retired'
                ? 'Este enlace de encuesta fue retirado permanentemente y ya no está disponible.'
                : 'Esta encuesta ya no está disponible.');
          } else {
            setError('Encuesta no encontrada o no está activa.');
          }
          return;
        }
        const data = await res.json();
        if (controller.signal.aborted || flowEpochRef.current !== epoch) return;
        if (typeof data.respondent_token === 'string' && data.respondent_token) {
          respondentTokenRef.current = data.respondent_token;
          try { window.sessionStorage.setItem(storageKey, data.respondent_token); } catch { /* best effort */ }
        }
        setSurvey(data.survey);
        const items: Question[] = data.questions || [];
        setQuestions(items);
        const welcome = Boolean(data.survey.welcome_title || data.survey.welcome_description);
        const restored = draft && draft.survey === data.survey.id && draft.token === respondentTokenRef.current;
        if (restored) {
          const route = surveyRoute(items, q => draft.answers[q.id] || '');
          const position = route.findIndex(index => items[index].id === draft.current);
          if (position >= 0) {
            setAnswers(draft.answers);
            setFileUploadIds(draft.uploads);
            setRemember(draft.remember);
            setStep(route[position]);
            setNavigationHistory([...(welcome ? [-1] : []), ...route.slice(0, position)]);
            startedAtRef.current = draft.started;
            setRecovered(true);
            return;
          }
        }
        setStep(welcome ? -1 : 0);
      } catch (loadError) {
        if (controller.signal.aborted || flowEpochRef.current !== epoch) return;
        setError(loadError instanceof Error ? 'Error al cargar la encuesta.' : 'Error al cargar la encuesta.');
      } finally {
        if (!controller.signal.aborted && flowEpochRef.current === epoch) setLoading(false);
      }
    };
    void loadSurvey();

    return () => {
      if (flowEpochRef.current === epoch) flowEpochRef.current += 1;
      controller.abort();
      submitAbortRef.current?.abort();
      telemetryControllersRef.current.forEach(activeController => activeController.abort());
      telemetryControllersRef.current.clear();
    };
  }, [slug, recipientToken]);

  const currentQuestion = step >= 0 && step < questions.length ? questions[step] : null;

  useEffect(() => {
    if (currentQuestion) trackSession('reached', currentQuestion.id);
  }, [currentQuestion, trackSession]);

  const currentValue = currentQuestion ? answerValue(currentQuestion) : '';
  useEffect(() => {
    if (!survey || !currentQuestion || submitted || loading || !dateAnswers.valid) return;
    if (!remember && step === 0 && !Object.keys(answers).length && !currentValue && !recovered) {
      clearSurveyDraft(draftKey.current, respondentTokenRef.current);
      return;
    }
    const saved = saveSurveyDraft(draftKey.current, {
      survey: survey.id, token: respondentTokenRef.current, started: startedAtRef.current,
      current: currentQuestion.id, remember, uploads: fileUploadIds,
      answers: currentQuestion.type === 'date' ? { ...answers, [currentQuestion.id]: currentValue } : answers,
    });
    setDraftWarning(!saved);
  }, [survey, currentQuestion, submitted, loading, step, answers, currentValue, fileUploadIds, remember, recovered, dateAnswers.valid]);

  const showIssue = useCallback((route: number[], questionId: string, message: string) => {
    const position = route.findIndex(index => questions[index].id === questionId);
    if (position >= 0) {
      const welcome = survey?.welcome_title || survey?.welcome_description;
      setNavigationHistory([...(welcome ? [-1] : []), ...route.slice(0, position)]);
      setStep(route[position]);
    }
    setValidationError(message);
  }, [questions, survey]);

  const submitResponses = useCallback(async (route: number[]) => {
    if (submitInFlightRef.current) return;
    if (!dateAnswers.validate()) return;
    submitInFlightRef.current = true;
    setSubmitting(true);
    setValidationError('');
    const epoch = flowEpochRef.current;
    const controller = new AbortController();
    submitAbortRef.current?.abort();
    submitAbortRef.current = controller;
    try {
      const answersList = [];
      for (const index of route) {
        const question = questions[index];
        const value = answerValue(question);
        const upload = fileUploadIds[question.id];
        const issue = validatePublicAnswer(question, value, upload);
        if (issue) {
          showIssue(route, question.id, issue);
          return;
        }
        if (value.trim() || upload) answersList.push({ question_id: question.id, value, upload_id: upload });
      }

      const res = await fetch(`/api/public/surveys/${encodeURIComponent(slug)}/submit`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        signal: controller.signal,
        body: JSON.stringify({
          respondent_token: respondentTokenRef.current,
          recipient_token: recipientToken,
          source: 'direct',
          started_at: startedAtRef.current,
          answers: answersList,
        }),
      });
      if (controller.signal.aborted || flowEpochRef.current !== epoch) return;

      if (res.ok) {
        clearSurveyDraft(draftKey.current, respondentTokenRef.current);
        try { window.sessionStorage.removeItem(surveySessionStorageKey(slug, recipientToken)); } catch { /* optional */ }
        setSubmitted(true);
        return;
      }
      const payload = await res.json().catch(() => ({}));
      if (flowEpochRef.current === epoch) {
        if (payload.question_id && fileUploadIds[payload.question_id]) {
          setFileUploadIds(previous => ({ ...previous, [payload.question_id]: '' }));
          setAnswers(previous => ({ ...previous, [payload.question_id]: '' }));
        }
        showIssue(route, payload.question_id, typeof payload.error === 'string' ? payload.error : 'No se pudo enviar la encuesta.');
      }
    } catch (submitError) {
      if (!controller.signal.aborted && flowEpochRef.current === epoch) {
        setValidationError('Error al enviar respuestas. Intenta nuevamente.');
      }
    } finally {
      if (flowEpochRef.current === epoch) {
        submitInFlightRef.current = false;
        setSubmitting(false);
      }
      if (submitAbortRef.current === controller) submitAbortRef.current = null;
    }
  }, [answerValue, dateAnswers.validate, fileUploadIds, questions, recipientToken, slug, showIssue]);

  const goNext = useCallback(async () => {
    if (submitInFlightRef.current || submitting || uploading) return;
    if (currentQuestion?.type === 'date' && !dateAnswers.validate()) return;
    const currentAnswer = currentQuestion ? answerValue(currentQuestion) : '';
    ensureSessionStarted();
    setValidationError('');

    if (currentQuestion) {
      const issue = validatePublicAnswer(currentQuestion, currentAnswer, fileUploadIds[currentQuestion.id]);
      if (issue) {
        setValidationError(issue);
        return;
      }
    }
    setRecovered(false);

    if (step === -1) {
      // Welcome → first question
      setNavigationHistory(current => [...current, -1]);
      setStep(0);
      return;
    }

    if (currentQuestion) {
      // Advancing is explicit confirmation, including a complete date still focused.
      if (currentQuestion.type === 'date') setAnswers(previous => ({ ...previous, [currentQuestion.id]: currentAnswer }));
      if (currentAnswer.trim() || fileUploadIds[currentQuestion.id]) trackSession('answered', currentQuestion.id);
    }

    const route = surveyRoute(questions, answerValue);
    const next = route[route.indexOf(step) + 1];
    if (next !== undefined) {
      setNavigationHistory(current => [...current, step]);
      setStep(next);
    } else {
      await submitResponses(route);
    }
  }, [step, currentQuestion, answerValue, dateAnswers.validate, fileUploadIds, questions, submitResponses, submitting, uploading, ensureSessionStarted, trackSession]);

  const goPrev = () => {
    if (submitInFlightRef.current || submitting || uploading) return;
    if (navigationHistory.length === 0) return;
    if (currentQuestion?.type === 'date') {
      if (!dateAnswers.validate()) {
        setValidationError('Revisa la fecha antes de volver a la pregunta anterior. Tu respuesta se conserva.');
        return;
      }
      const value = answerValue(currentQuestion);
      setAnswers(previous => ({ ...previous, [currentQuestion.id]: value }));
    }
    setValidationError('');
    setStep(navigationHistory[navigationHistory.length - 1]);
    setNavigationHistory(navigationHistory.slice(0, -1));
  };

  const handleFileUpload = async (questionId: string, file: File) => {
    ensureSessionStarted();
    const epoch = flowEpochRef.current;
    setUploading(true);
    setValidationError('');
    try {
      const form = new FormData();
      form.append('file', file);
      form.append('question_id', questionId);
      form.append('respondent_token', respondentTokenRef.current);
      const query = recipientToken ? `?recipient=${encodeURIComponent(recipientToken)}` : '';
      const res = await fetch(`/api/public/surveys/${encodeURIComponent(slug)}/upload${query}`, {
        method: 'POST',
        body: form,
      });
      if (flowEpochRef.current !== epoch) return;
      if (res.ok) {
        const data = await res.json();
        if (flowEpochRef.current !== epoch) return;
        setFileUploadIds(prev => ({ ...prev, [questionId]: data.upload_id }));
        setAnswers(prev => ({ ...prev, [questionId]: data.filename || file.name }));
        return;
      }
      const payload = await res.json().catch(() => ({}));
      if (flowEpochRef.current === epoch) setValidationError(typeof payload.error === 'string' ? payload.error : 'No se pudo subir el archivo.');
    } catch {
      if (flowEpochRef.current === epoch) setValidationError('Error al subir archivo.');
    } finally {
      if (flowEpochRef.current === epoch) setUploading(false);
    }
  };

  // Keyboard navigation
  useEffect(() => {
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.defaultPrevented || e.isComposing) return;
      if (e.key === 'Enter' && !e.shiftKey) {
        const target = e.target;
        if ((target instanceof HTMLInputElement && target.type === 'checkbox') || target instanceof HTMLTextAreaElement || target instanceof HTMLButtonElement || (target instanceof HTMLElement && target.isContentEditable)) return;
        e.preventDefault();
        goNext();
      }
    };
    window.addEventListener('keydown', handleKeyDown);
    return () => window.removeEventListener('keydown', handleKeyDown);
  }, [goNext]);

  const b = survey?.branding || {};
  const accent = b.accent_color || '#10b981';
  const bgColor = b.bg_color || '#ffffff';
  const textColor = b.text_color || '#0f172a';
  const fontFamily = b.font_family || 'Inter';
  const titleSizeMap: Record<string, string> = { sm: '1.25rem', md: '1.75rem', lg: '2.25rem', xl: '3rem' };
  const titlePx = titleSizeMap[b.title_size || 'lg'] || '2.25rem';
  const btnStyleMap: Record<string, string> = { rounded: 'rounded-lg', pill: 'rounded-full', square: 'rounded-none' };
  const btnClass = btnStyleMap[b.button_style || 'rounded'] || 'rounded-lg';
  const alignCenter = b.question_align === 'center';
  const buttonForeground = (() => {
    const luminance = (hex: string) => {
      const channels = [1, 3, 5].map(index => parseInt(hex.slice(index, index + 2), 16) / 255).map(value => value <= 0.03928 ? value / 12.92 : ((value + 0.055) / 1.055) ** 2.4);
      return channels[0] * 0.2126 + channels[1] * 0.7152 + channels[2] * 0.0722;
    };
    if (!/^#[0-9A-Fa-f]{6}$/.test(accent)) return '#FFFFFF';
    const backgroundLuminance = luminance(accent);
    const whiteContrast = 1.05 / (backgroundLuminance + 0.05);
    const darkLuminance = luminance('#0F172A');
    const darkContrast = (Math.max(backgroundLuminance, darkLuminance) + 0.05) / (Math.min(backgroundLuminance, darkLuminance) + 0.05);
    return whiteContrast >= darkContrast ? '#FFFFFF' : '#0F172A';
  })();
  const logoClass = b.logo_size === 'sm' ? 'h-8' : b.logo_size === 'lg' ? 'h-16' : 'h-12';
  const fontUrl = `https://fonts.googleapis.com/css2?family=${encodeURIComponent(fontFamily)}:wght@400;500;600;700&display=swap`;

  if (loading) {
    return (
      <div className="flex min-h-[100dvh] items-center justify-center" style={{ backgroundColor: bgColor }}>
        <link href={fontUrl} rel="stylesheet" />
        <Loader2 className="w-8 h-8 animate-spin" style={{ color: accent }} />
      </div>
    );
  }

  if (error) {
    return (
      <div className="flex min-h-[100dvh] flex-col items-center justify-center p-8" style={{ backgroundColor: bgColor }}>
        <AlertCircle className="w-12 h-12 text-slate-400 mb-4" />
        <p className="text-lg text-slate-600">{error}</p>
      </div>
    );
  }

  if (!survey) return null;

  // Thank you screen
  if (submitted) {
    const redirectURL = safeSurveyRedirect(survey.thank_you_redirect_url || '');
    const finish = () => {
      if (redirectURL) {
        window.location.assign(redirectURL);
        return;
      }
      setCloseBlocked(false);
      window.close();
      window.setTimeout(() => setCloseBlocked(true), 250);
    };
    return (
      <div className="relative flex min-h-[100dvh] flex-col items-center justify-center overflow-hidden px-6 py-[max(2rem,env(safe-area-inset-top))] pb-[max(2rem,env(safe-area-inset-bottom))]" style={{ backgroundColor: bgColor, color: textColor, fontFamily: `'${fontFamily}', sans-serif` }}>
        <link href={fontUrl} rel="stylesheet" />
        {b.bg_image_url && <><div className="absolute inset-0 bg-cover" style={{ backgroundImage: `url(${b.bg_image_url})`, backgroundPosition: b.bg_position || 'center' }} /><div className="absolute inset-0 bg-black" style={{ opacity: Number(b.bg_overlay || 0) }} /></>}
        <div className="survey-step-enter relative z-10 flex w-full max-w-lg flex-col items-center text-center motion-reduce:animate-none">
        <div className="mb-6 flex h-16 w-16 items-center justify-center rounded-full" style={{ backgroundColor: accent + '20' }}>
          <Check className="w-8 h-8" style={{ color: accent }} />
        </div>
        <h1 className="text-3xl font-bold mb-3 text-center" style={{ color: textColor, fontSize: titlePx }}>
          {survey.thank_you_title || '¡Gracias!'}
        </h1>
        <p className="text-lg text-center max-w-md" style={{ color: textColor, opacity: 0.6 }}>
          {survey.thank_you_message || 'Tus respuestas han sido registradas exitosamente.'}
        </p>
        <button type="button" onClick={finish} className={`mt-8 inline-flex min-h-12 items-center justify-center gap-2 px-7 font-semibold shadow-md transition-[transform,box-shadow] duration-200 hover:-translate-y-0.5 hover:shadow-lg focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-offset-2 motion-reduce:transform-none motion-reduce:transition-none ${btnClass}`} style={{ backgroundColor: accent, color: buttonForeground, '--tw-ring-color': accent } as React.CSSProperties}>{redirectURL ? <>Continuar <ArrowRight className="h-4 w-4" /></> : 'Cerrar'}</button>
        {closeBlocked && <p className="mt-4 max-w-sm text-sm leading-6 opacity-65" role="status">Tu respuesta ya fue enviada. El navegador no permitió cerrar esta pestaña; puedes cerrarla manualmente con tranquilidad.</p>}
        </div>
      </div>
    );
  }

  // Welcome screen
  if (step === -1) {
    return (
      <div
        className="relative flex min-h-[100dvh] flex-col items-center justify-center overflow-hidden px-6 py-[max(2rem,env(safe-area-inset-top))] pb-[max(2rem,env(safe-area-inset-bottom))]"
        style={{
          backgroundColor: bgColor,
          fontFamily: `'${fontFamily}', sans-serif`,
        }}
      >
        <link href={fontUrl} rel="stylesheet" />
        {b.bg_image_url && (
          <>
            <div className="absolute inset-0 bg-cover" style={{ backgroundImage: `url(${b.bg_image_url})`, backgroundPosition: b.bg_position || 'center' }} />
            <div className="absolute inset-0 bg-black" style={{ opacity: Number(b.bg_overlay || 0) }} />
          </>
        )}
        <div className={`survey-step-enter relative max-w-lg motion-reduce:animate-none ${alignCenter ? 'text-center' : 'text-left'}`}>
          {b.logo_url && (
            <img src={b.logo_url} alt="" className={`${logoClass} mb-8 max-w-[70%] object-contain ${alignCenter ? 'mx-auto' : ''}`} />
          )}
          <h1 className="font-bold mb-4" style={{ color: textColor, fontSize: titlePx }}>
            {survey.welcome_title || survey.name}
          </h1>
          {survey.welcome_description && (
            <p className="text-lg mb-8" style={{ color: textColor, opacity: 0.6 }}>{survey.welcome_description}</p>
          )}
          <button
            onClick={goNext}
            disabled={submitting}
            className={`inline-flex min-h-12 items-center gap-2 px-8 py-3.5 ${btnClass} font-semibold text-lg shadow-md transition-[transform,box-shadow] duration-200 hover:-translate-y-0.5 hover:shadow-lg focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-offset-2 motion-reduce:transform-none motion-reduce:transition-none disabled:cursor-not-allowed disabled:opacity-60`}
            style={{ backgroundColor: accent, color: buttonForeground, '--tw-ring-color': accent } as React.CSSProperties}
          >
            Comenzar <ArrowRight className="w-5 h-5" />
          </button>
          <p className="text-sm mt-6" style={{ color: textColor, opacity: 0.4 }}>{questions.length} pregunta{questions.length !== 1 ? 's' : ''}</p>
        </div>
      </div>
    );
  }

  // Question screen
  if (!currentQuestion) return null;

  const progress = ((step + 1) / questions.length) * 100;

  return (
    <div ref={containerRef} className="flex min-h-[100dvh] flex-col overflow-hidden" style={{ backgroundColor: bgColor, color: textColor, fontFamily: `'${fontFamily}', sans-serif`, '--survey-accent': accent } as React.CSSProperties}>
      <link href={fontUrl} rel="stylesheet" />
      {/* Progress bar */}
      <div className="fixed top-0 left-0 right-0 h-1 bg-slate-100 z-50">
        <div className="h-full transition-[width] duration-[180ms] ease-out motion-reduce:transition-none" style={{ width: `${progress}%`, backgroundColor: accent }} />
      </div>

      {/* Question */}
      <div className="flex min-h-[32rem] flex-1 items-center justify-center px-6 py-[max(4rem,env(safe-area-inset-top))] pb-[max(6rem,env(safe-area-inset-bottom))] sm:px-8">
        <div key={currentQuestion.id} className={`survey-step-enter min-w-0 w-full max-w-xl [overflow-wrap:anywhere] motion-reduce:animate-none ${alignCenter ? 'text-center' : 'text-left'}`}>
          {recovered && <p role="status" className="mb-3 text-sm font-medium">Retomaste tu encuesta donde la dejaste.</p>}
          {/* Question number */}
          <div className={`flex items-center gap-2 mb-4 ${alignCenter ? 'justify-center' : ''}`}>
            <span className="text-sm font-medium" style={{ color: accent }}>{step + 1}</span>
            <span className="text-sm" style={{ color: textColor, opacity: 0.4 }}>/ {questions.length}</span>
            {currentQuestion.required && <span className="text-xs text-red-400">*</span>}
          </div>

          {/* Title */}
          <h2 className="font-bold mb-2" style={{ color: textColor, fontSize: `calc(${titlePx} * 0.75)` }}>
            {currentQuestion.title}
          </h2>
          {currentQuestion.description && (
            <p className="text-base mb-8" style={{ color: textColor, opacity: 0.5 }}>{currentQuestion.description}</p>
          )}

          {/* Input */}
          <div className="mb-8">
            <QuestionInput
              key={currentQuestion.id}
              question={currentQuestion}
              value={answers[currentQuestion.id] || ''}
              onChange={(val) => { ensureSessionStarted(); setValidationError(''); setAnswers(prev => ({ ...prev, [currentQuestion.id]: val })); }}
              onDateDraftStateChange={dateAnswers.track(currentQuestion.id)}
              onFileUpload={(file) => handleFileUpload(currentQuestion.id, file)}
              uploaded={Boolean(fileUploadIds[currentQuestion.id])}
              uploading={uploading}
              disabled={submitting}
              accent={accent}
            />
          </div>

          {/* Validation error */}
          {validationError && (
            <p className="mb-4 flex items-center gap-1 text-sm text-red-500" role="alert">
              <AlertCircle className="w-4 h-4" /> {validationError}
            </p>
          )}

          {/* Next button */}
          <button
            onClick={goNext}
            disabled={submitting || uploading}
            className={`inline-flex min-h-12 items-center gap-2 px-6 py-3 ${btnClass} font-medium shadow-md transition-[transform,box-shadow] duration-200 hover:-translate-y-0.5 hover:shadow-lg focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-offset-2 motion-reduce:transform-none motion-reduce:transition-none disabled:cursor-not-allowed disabled:opacity-60`}
            style={{ backgroundColor: accent, color: buttonForeground, '--tw-ring-color': accent } as React.CSSProperties}
          >
            {submitting ? (
              <><Loader2 className="w-4 h-4 animate-spin" /> Enviando...</>
            ) : step === questions.length - 1 ? (
              <><Check className="w-4 h-4" /> Enviar</>
            ) : (
              <>Siguiente <ArrowRight className="w-4 h-4" /></>
            )}
          </button>

          <label className="mt-4 flex min-h-11 w-fit max-w-full cursor-pointer items-center gap-2 pr-10 text-sm">
            <input type="checkbox" checked={remember} disabled={submitting}
              onChange={event => setRemember(event.target.checked)} className="h-4 w-4 shrink-0" style={{ accentColor: accent }} />
            Guardar mis respuestas en este dispositivo por 24 horas
          </label>
          {remember && <p className="max-w-sm pr-10 text-xs">Solo en un dispositivo personal. Se borrarán al enviar la encuesta.</p>}
          {draftWarning && <p role="status" className="mt-2 text-sm">No se pudo guardar el progreso. Mantén abierta esta pestaña.</p>}
        </div>
      </div>

      {/* Navigation */}
      <div className="fixed bottom-[max(1rem,env(safe-area-inset-bottom))] right-[max(1rem,env(safe-area-inset-right))] flex flex-col gap-1">
        <button aria-label="Pregunta anterior" onClick={goPrev} disabled={submitting || uploading || navigationHistory.length === 0} className="p-2 rounded-lg bg-white shadow border border-slate-200 text-slate-600 hover:bg-slate-50 disabled:cursor-not-allowed disabled:opacity-30">
          <ChevronUp className="w-4 h-4" />
        </button>
        <button aria-label="Siguiente pregunta" onClick={goNext} disabled={submitting || uploading} className="p-2 rounded-lg bg-white shadow border border-slate-200 text-slate-600 hover:bg-slate-50 disabled:cursor-not-allowed disabled:opacity-30">
          <ChevronDown className="w-4 h-4" />
        </button>
      </div>
    </div>
  );
}

// ─── Question Input Renderer ────────────────────────────────────────────────

function QuestionInput({ question, value, onChange, onDateDraftStateChange, onFileUpload, uploaded, uploading, disabled, accent }: {
  question: Question; value: string; onChange: (v: string) => void;
  onDateDraftStateChange: (state: OperationalDateDraftState) => void;
  onFileUpload: (f: File) => void; uploaded: boolean; uploading: boolean; disabled: boolean; accent: string;
}) {
  const config = question.config || {};

  switch (question.type) {
    case 'short_text':
    case 'email':
    case 'phone':
      return (
        <input
          autoFocus
          disabled={disabled}
          type={question.type === 'email' ? 'email' : question.type === 'phone' ? 'tel' : 'text'}
          value={value}
          onChange={(e) => onChange(e.target.value)}
          placeholder={config.placeholder || (question.type === 'email' ? 'nombre@ejemplo.com' : question.type === 'phone' ? '+51 999 999 999' : 'Escribe tu respuesta...')}
          className="survey-focus w-full border-b-2 border-slate-200 bg-transparent py-3 text-xl outline-none transition-colors duration-200 motion-reduce:transition-none"
          style={{ '--tw-ring-color': accent } as React.CSSProperties}
        />
      );

    case 'long_text':
      return (
        <textarea
          autoFocus
          disabled={disabled}
          value={value}
          onChange={(e) => onChange(e.target.value)}
          placeholder={config.placeholder || 'Escribe tu respuesta...'}
          rows={4}
          className="survey-focus w-full resize-y border-b-2 border-slate-200 bg-transparent py-3 text-lg outline-none transition-colors duration-200 motion-reduce:transition-none"
        />
      );

    case 'single_choice':
      return (
        <div className="space-y-2">
          {(config.options || []).map((opt, i) => (
            <button
              key={i}
              disabled={disabled}
              aria-pressed={value === opt}
              onClick={() => onChange(opt)}
              className={`w-full flex items-center gap-3 px-4 py-3 rounded-xl border-2 text-left transition-all ${
                value === opt ? 'bg-emerald-50 border-emerald-500 text-emerald-700' : 'border-slate-200 hover:border-slate-300 text-slate-700'
              }`}
              style={value === opt ? { borderColor: accent, backgroundColor: accent + '10', color: accent } : {}}
            >
              <span className={`w-6 h-6 rounded-full border-2 flex items-center justify-center flex-shrink-0 ${
                value === opt ? 'border-emerald-500' : 'border-slate-300'
              }`} style={value === opt ? { borderColor: accent } : {}}>
                {value === opt && <span className="w-3 h-3 rounded-full" style={{ backgroundColor: accent }} />}
              </span>
              <span className="flex-1 font-medium">{opt}</span>
              <span className="text-xs text-slate-400 uppercase font-medium">{String.fromCharCode(65 + i)}</span>
            </button>
          ))}
        </div>
      );

    case 'multiple_choice': {
      const selected = surveyChoices(value);
      const toggle = (opt: string) => {
        const newSel = selected.includes(opt) ? selected.filter(s => s !== opt) : [...selected, opt];
        onChange(newSel.length ? JSON.stringify(newSel) : '');
      };
      return (
        <div className="space-y-2">
          {(config.options || []).map((opt, i) => (
            <button
              key={i}
              disabled={disabled}
              aria-pressed={selected.includes(opt)}
              onClick={() => toggle(opt)}
              className={`w-full flex items-center gap-3 px-4 py-3 rounded-xl border-2 text-left transition-all ${
                selected.includes(opt) ? 'bg-emerald-50 border-emerald-500' : 'border-slate-200 hover:border-slate-300'
              }`}
              style={selected.includes(opt) ? { borderColor: accent, backgroundColor: accent + '10' } : {}}
            >
              <span className={`w-5 h-5 rounded border-2 flex items-center justify-center flex-shrink-0 ${
                selected.includes(opt) ? 'border-emerald-500 bg-emerald-500' : 'border-slate-300'
              }`} style={selected.includes(opt) ? { borderColor: accent, backgroundColor: accent } : {}}>
                {selected.includes(opt) && <Check className="w-3 h-3 text-white" />}
              </span>
              <span className="flex-1 font-medium text-slate-700">{opt}</span>
            </button>
          ))}
        </div>
      );
    }

    case 'rating': {
      const max = config.max_rating || 5;
      const current = parseInt(value) || 0;
      return (
        <div className="flex flex-wrap items-center gap-1">
          {Array.from({ length: max }, (_, i) => i + 1).map((n) => (
            <button
              key={n}
              disabled={disabled}
              onClick={() => onChange(String(n))}
              aria-label={`${n} de ${max} estrellas`}
              aria-pressed={current === n}
              className="flex h-11 w-11 items-center justify-center rounded-lg transition-transform hover:scale-105 motion-reduce:transform-none"
            >
              <Star
                className={`w-10 h-10 ${n <= current ? 'fill-amber-400 text-amber-400' : 'text-slate-200'}`}
              />
            </button>
          ))}
          {current > 0 && <span className="ml-3 text-lg font-medium text-slate-600">{current}/{max}</span>}
        </div>
      );
    }

    case 'likert': {
      const scale = config.likert_scale || 5;
      const current = parseInt(value) || 0;
      return (
        <div>
          <div className="flex items-center justify-between mb-2">
            <span className="text-sm text-slate-400">{config.likert_min || '1'}</span>
            <span className="text-sm text-slate-400">{config.likert_max || String(scale)}</span>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            {Array.from({ length: scale }, (_, i) => i + 1).map((n) => (
              <button
                key={n}
                disabled={disabled}
                onClick={() => onChange(String(n))}
                aria-pressed={current === n}
                className={`min-w-11 flex-1 py-3 rounded-xl border-2 font-medium text-lg transition-all ${
                  current === n ? 'text-white' : 'border-slate-200 text-slate-600 hover:border-slate-300'
                }`}
                style={current === n ? { backgroundColor: accent, borderColor: accent } : {}}
              >
                {n}
              </button>
            ))}
          </div>
        </div>
      );
    }

    case 'date':
      return (
        <OperationalDatePicker mode="date" label={question.title || 'Fecha'} value={value} onChange={onChange}
          onDraftStateChange={onDateDraftStateChange} disabled={disabled} required={question.required} showQuickValues={false}
          inputClassName="survey-focus border-b-2 border-slate-200 bg-transparent py-3 text-xl" />
      );

    case 'file_upload':
      return (
        <div>
          {uploaded ? (
            <div className="flex items-center gap-3 p-4 bg-emerald-50 rounded-xl border border-emerald-200">
              <Check className="w-5 h-5 text-emerald-600" />
              <span className="text-sm text-emerald-700 font-medium">{value || 'Archivo subido'}</span>
            </div>
          ) : (
            <label className={`flex h-40 w-full flex-col items-center justify-center rounded-xl border-2 border-dashed border-slate-300 transition-colors ${disabled ? 'cursor-not-allowed opacity-60' : 'cursor-pointer hover:border-slate-400'}`}>
              {uploading ? (
                <Loader2 className="w-8 h-8 animate-spin text-slate-400" />
              ) : (
                <>
                  <Upload className="w-8 h-8 text-slate-400 mb-2" />
                  <span className="text-sm text-slate-500">Haz clic para subir un archivo</span>
                  <span className="text-xs text-slate-400 mt-1">Máximo {config.max_size_mb || 10}MB</span>
                </>
              )}
              <input
                type="file"
                disabled={disabled}
                className="hidden"
                onChange={(e) => {
                  const file = e.target.files?.[0];
                  e.target.value = '';
                  if (file) onFileUpload(file);
                }}
              />
            </label>
          )}
        </div>
      );

    default:
      return (
        <input
          autoFocus
          disabled={disabled}
          value={value}
          onChange={(e) => onChange(e.target.value)}
          placeholder="Escribe tu respuesta..."
          className="survey-focus w-full border-b-2 border-slate-200 bg-transparent py-3 text-xl outline-none transition-colors duration-200 motion-reduce:transition-none"
        />
      );
  }
}
