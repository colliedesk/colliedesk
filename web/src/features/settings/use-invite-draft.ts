import { useState } from 'react';
import type { Dispatch, SetStateAction } from 'react';

// The invites being typed: the addresses and the roles picked for them (null until a person picks some, which means
// the Agent role). It lives where the page does, not in the tab that shows the form, so opening People and coming back
// finds it as it was left.
export interface InviteDraft {
  text: string;
  setText: Dispatch<SetStateAction<string>>;
  picked: string[] | null;
  setPicked: Dispatch<SetStateAction<string[] | null>>;
}

export function useInviteDraft(): InviteDraft {
  const [text, setText] = useState('');
  const [picked, setPicked] = useState<string[] | null>(null);
  return { text, setText, picked, setPicked };
}
