// A chat message with only a picture, a video or a file has no words: the channel writes what it is ("[picture]").
// When the card shows the file itself, that line says nothing more.
const fileMark = /^(\s*\[(picture|video|file(: [^\]]*)?|file not received: [^\]]*)\])+\s*$/;
export const onlyFileMarks = (text: string) => fileMark.test(text);
