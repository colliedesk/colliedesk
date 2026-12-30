import { useEffect, useId, useRef, useState } from 'react';
import type { FormEvent } from 'react';
import { SignupError } from '../../api/cloud-signup';
import type { SignupAnswers } from '../../api/cloud-signup';
import { messages } from '../../messages';
import { signInMessages } from './sign-in-messages';
import { signupMessages } from './signup-messages';
import { useNameFields } from './name-fields';

interface CloudSignupProps {
  // onCreate rejects with a SignupError that says why the server refused.
  onCreate: (workspaceName: string, answers: Partial<SignupAnswers>) => Promise<void>;
  // onSignIn leaves sign-up for the sign-in of an existing workspace.
  onSignIn: () => void;
  onUseAnotherAccount: () => void;
  // onBackToWorkspaces is given when the email already has workspaces: the way out is then their list.
  onBackToWorkspaces?: () => void;
  // buying is true when the visitor came to buy a plan: payment follows, not a free trial.
  buying?: boolean;
  // known is the name the identity provider has for this person: the form starts from it.
  known?: { first: string; last: string };
  // optionalQuestions is true for a visitor who came with a plan in mind (to buy it, or to try it): the three
  // questions then wait, collapsed. Every question may be left out either way (#242): a first name and the workspace name are asked for.
  optionalQuestions?: boolean;
}

const nameLength = { min: 2, max: 60 };
const questions = ['goal', 'role', 'source'] as const;
type Question = typeof questions[number];
type Problem = keyof typeof signupMessages.signupErrors;
// The answers offered are the words of each listed value; a value missing from the copy fails to compile.
const answerLabels: { [Q in Question]: Record<SignupAnswers[Q], string> } = {
  goal: signupMessages.signupQuestions.goal.options, role: signupMessages.signupQuestions.role.options, source: signupMessages.signupQuestions.source.options,
};

// CloudSignup is shown when the identity provider vouched for an email that has no workspace yet, or whose person
// chose to create one beside those it has.
export function CloudSignup({ onCreate, onSignIn, onUseAnotherAccount, onBackToWorkspaces, buying = false, optionalQuestions = false, known }: CloudSignupProps) {
  const { fields: nameFields, read: readName } = useNameFields({ known });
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
  // The value is a key of answerLabels[question], so it is a listed answer of that question.
  const answer = (question: Question) => (value: string) =>
    setAnswers((current) => ({ ...current, [question]: value || undefined }) as Partial<SignupAnswers>);
  // An email that already had a trial cannot start another: signing in is then the one thing left to do here.
  const usedTrial = problem === 'trial_already_used';
  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (usedTrial) return;
    const person = readName();
    if (!person) { setProblem(undefined); return; }
    const trimmed = name.trim();
    if (trimmed.length < nameLength.min || trimmed.length > nameLength.max) { setProblem('invalid'); return; }
    setPending(true);
    setProblem(undefined);
    onCreate(trimmed, { ...person, ...answers }).catch((error: unknown) => {
      setProblem(error instanceof SignupError ? error.reason : 'unavailable');
      setRefusals((count) => count + 1);
    }).finally(() => setPending(false));
  };
  const field = (question: Question) => ({ question, value: answers[question], onChange: answer(question) });
  const questionFields = <div className="signup-questions">
    <QuestionField {...field('goal')} />
    <div className="signup-pickers">
      <PickerField {...field('role')} />
      <PickerField {...field('source')} />
    </div>
  </div>;
  const message = problem && signupMessages.signupErrors[problem];
  return (
    <form className="cloud-signup" onSubmit={submit} noValidate>
      {/* The page around the form carries its title (RedeemPage, signingUp). After a used trial nothing here can be
          answered any more: the form keeps only the refusal and the ways on. */}
      {!usedTrial && <>
        <p className="muted-copy">{!onBackToWorkspaces && `${signupMessages.noWorkspaceYet} `}{buying ? signupMessages.signupBuyingExplanation : signupMessages.signupExplanation}</p>
        {nameFields}
        <label className="field"><span>{messages.workspaceName}</span>
          <input value={name} autoComplete="organization" maxLength={nameLength.max * 2} onChange={(event) => setName(event.target.value)} /></label>
        {optionalQuestions ? <details className="signup-optional"><summary>{signupMessages.signupOptional}</summary>{questionFields}</details> : questionFields}
      </>}
      {message && <p ref={alert} id={alertID} role="alert" tabIndex={-1} className="error-copy">{message}</p>}
      {usedTrial ? <button type="button" className="primary-action" onClick={onBackToWorkspaces ?? onSignIn}>{signupMessages.signInToWorkspace}</button>
        : <button type="submit" className="primary-action" disabled={pending}>{pending ? signupMessages.creatingWorkspace : buying ? signupMessages.createWorkspaceAndPay : signupMessages.startTrial}</button>}
      <button type="button" className="link-button" onClick={onBackToWorkspaces ?? onUseAnotherAccount}>{onBackToWorkspaces ? signInMessages.chooseWorkspace : signupMessages.useAnotherAccount}</button>
    </form>
  );
}

interface QuestionFieldProps {
  question: Question;
  value?: string;
  onChange: (value: string) => void;
}

// QuestionField is the goal: a radio group, so every answer is visible and arrow keys move between them.
function QuestionField({ question, value, onChange }: QuestionFieldProps) {
  return (
    <fieldset className="signup-question">
      <legend>{signupMessages.signupQuestions[question].legend}</legend>
      {Object.entries(answerLabels[question]).map(([option, label]) => (
        <label key={option} className="check-row"><input type="radio" name={`signup-${question}`} checked={value === option}
          onChange={() => onChange(option)} /><span>{label}</span></label>))}
    </fieldset>
  );
}

// PickerField is a short question as a drop-down, so the form and its button fit a laptop screen. It
// starts on an empty prompt: nobody is counted as an answer they did not pick.
function PickerField({ question, value, onChange }: QuestionFieldProps) {
  return (
    <label className="field"><span>{signupMessages.signupQuestions[question].legend}</span>
      <select value={value ?? ''}
        onChange={(event) => onChange(event.target.value)}>
        <option value="">{signupMessages.signupChooseOne}</option>
        {Object.entries(answerLabels[question]).map(([option, label]) => <option key={option} value={option}>{label}</option>)}
      </select></label>
  );
}
