import { useEffect, useId, useRef, useState } from 'react';
import type { FormEvent } from 'react';
import { SignupError } from '../../api/cloud-signup';
import type { SignupAnswers } from '../../api/cloud-signup';
import { messages } from '../../messages';
import { signupMessages } from './signup-messages';

interface CloudSignupProps {
  // onCreate rejects with a SignupError that says why the server refused.
  onCreate: (workspaceName: string, answers: Partial<SignupAnswers>) => Promise<void>;
  // onSignIn leaves sign-up for the sign-in of an existing workspace.
  onSignIn: () => void;
  onUseAnotherAccount: () => void;
  // buying is true when the visitor came to buy a plan: payment follows, not a free trial.
  buying?: boolean;
  // optionalQuestions is true for a visitor who came with a plan in mind (to buy it, or to try it): the
  // workspace name is then the only answer asked for, and the three questions wait, collapsed, to be answered or not.
  optionalQuestions?: boolean;
}

const nameLength = { min: 2, max: 60 };
const questions = ['goal', 'role', 'source'] as const;
type Question = typeof questions[number];
type Problem = keyof typeof signupMessages.signupErrors | 'unanswered';
// The answers offered are the words of each listed value; a value missing from the copy fails to compile.
const answerLabels: { [Q in Question]: Record<SignupAnswers[Q], string> } = {
  goal: signupMessages.signupQuestions.goal.options, role: signupMessages.signupQuestions.role.options, source: signupMessages.signupQuestions.source.options,
};

function complete(answers: Partial<SignupAnswers>): answers is SignupAnswers {
  return questions.every((question) => answers[question] !== undefined);
}

// CloudSignup is shown when the identity provider vouched for an email that has no workspace yet.
export function CloudSignup({ onCreate, onSignIn, onUseAnotherAccount, buying = false, optionalQuestions = false }: CloudSignupProps) {
  const [name, setName] = useState('');
  const [answers, setAnswers] = useState<Partial<SignupAnswers>>({});
  const [pending, setPending] = useState(false);
  const [problem, setProblem] = useState<Problem>();
  // A refusal from the server takes the focus when it shows: the button was disabled while the request ran, so the
  // focus would otherwise fall to the page's body. Counted, so the same refusal twice is focused twice.
  const [refusals, setRefusals] = useState(0);
  const alert = useRef<HTMLParagraphElement>(null);
  useEffect(() => { if (refusals > 0) alert.current?.focus(); }, [refusals]);
  const alertID = useId();
  const fields = useRef<Partial<Record<Question, HTMLInputElement | HTMLSelectElement | null>>>({});
  // The questions unanswered when the form was sent: the alert names them, and its words (read out at once) do not
  // change with every answer. Each control stays marked until it is answered.
  const [named, setNamed] = useState<Question[]>([]);
  const missing = problem === 'unanswered' ? questions.filter((question) => answers[question] === undefined) : [];
  // The value is a key of answerLabels[question], so it is a listed answer of that question.
  const answer = (question: Question) => (value: string) =>
    setAnswers((current) => ({ ...current, [question]: value || undefined }) as Partial<SignupAnswers>);
  // An email that already had a trial cannot start another: signing in is then the one thing left to do here.
  const usedTrial = problem === 'trial_already_used';
  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (usedTrial) return;
    const trimmed = name.trim();
    if (trimmed.length < nameLength.min || trimmed.length > nameLength.max) { setProblem('invalid'); return; }
    if (!optionalQuestions && !complete(answers)) {
      const unanswered = questions.filter((question) => answers[question] === undefined);
      setProblem('unanswered');
      setNamed(unanswered);
      fields.current[unanswered[0]]?.focus();
      return;
    }
    setPending(true);
    setProblem(undefined);
    onCreate(trimmed, answers).catch((error: unknown) => {
      setProblem(error instanceof SignupError ? error.reason : 'unavailable');
      setRefusals((count) => count + 1);
    }).finally(() => setPending(false));
  };
  const field = (question: Question) => ({
    question, value: answers[question], onChange: answer(question), invalid: missing.includes(question) ? alertID : undefined,
    fieldRef: (element: HTMLInputElement | HTMLSelectElement | null) => { fields.current[question] = element; },
  });
  const questionFields = <div className="signup-questions">
    <QuestionField {...field('goal')} />
    <div className="signup-pickers">
      <PickerField {...field('role')} />
      <PickerField {...field('source')} />
    </div>
  </div>;
  const message = problem === 'unanswered' ? (missing.length > 0 ? signupMessages.signupAnswerEach(named.map((question) => signupMessages.signupStillToAnswer[question])) : undefined)
    : problem && signupMessages.signupErrors[problem];
  return (
    <form className="cloud-signup" onSubmit={submit} noValidate>
      {/* The page around the form carries its title (RedeemPage, signingUp). After a used trial nothing here can be
          answered any more: the form keeps only the refusal and the ways on. */}
      {!usedTrial && <>
        <p className="muted-copy">{buying ? signupMessages.signupBuyingExplanation : signupMessages.signupExplanation}</p>
        <label className="field"><span>{messages.workspaceName}</span>
          <input value={name} autoComplete="organization" maxLength={nameLength.max * 2} onChange={(event) => setName(event.target.value)} /></label>
        {optionalQuestions ? <details className="signup-optional"><summary>{signupMessages.signupOptional}</summary>{questionFields}</details> : questionFields}
      </>}
      {message && <p ref={alert} id={alertID} role="alert" tabIndex={-1} className="error-copy">{message}</p>}
      {usedTrial ? <button type="button" className="primary-action" onClick={onSignIn}>{signupMessages.signInToWorkspace}</button>
        : <button type="submit" className="primary-action" disabled={pending}>{pending ? signupMessages.creatingWorkspace : buying ? signupMessages.createWorkspaceAndPay : signupMessages.startTrial}</button>}
      <button type="button" className="link-button" onClick={onUseAnotherAccount}>{signupMessages.useAnotherAccount}</button>
    </form>
  );
}

interface QuestionFieldProps {
  question: Question;
  value?: string;
  onChange: (value: string) => void;
  // invalid is the id of the alert that says this question is still to answer.
  invalid?: string;
  fieldRef: (element: HTMLInputElement | HTMLSelectElement | null) => void;
}

// QuestionField is the goal: a radio group, so every answer is visible and arrow keys move between them.
function QuestionField({ question, value, onChange, invalid, fieldRef }: QuestionFieldProps) {
  return (
    <fieldset className="signup-question">
      <legend>{signupMessages.signupQuestions[question].legend}</legend>
      {Object.entries(answerLabels[question]).map(([option, label], index) => (
        <label key={option} className="check-row"><input type="radio" name={`signup-${question}`} required checked={value === option}
          aria-invalid={invalid ? true : undefined} aria-describedby={invalid} ref={index === 0 ? fieldRef : undefined}
          onChange={() => onChange(option)} /><span>{label}</span></label>))}
    </fieldset>
  );
}

// PickerField is a short question as a drop-down, so the form and its button fit a laptop screen. It
// starts on an empty prompt: nobody is counted as an answer they did not pick.
function PickerField({ question, value, onChange, invalid, fieldRef }: QuestionFieldProps) {
  return (
    <label className="field"><span>{signupMessages.signupQuestions[question].legend}</span>
      <select required value={value ?? ''} aria-invalid={invalid ? true : undefined} aria-describedby={invalid} ref={fieldRef}
        onChange={(event) => onChange(event.target.value)}>
        <option value="">{signupMessages.signupChooseOne}</option>
        {Object.entries(answerLabels[question]).map(([option, label]) => <option key={option} value={option}>{label}</option>)}
      </select></label>
  );
}
