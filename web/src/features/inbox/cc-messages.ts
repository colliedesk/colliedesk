// Strings of the Cc box (cc-field.tsx): they load with it, not with the first screen, which has a size budget.
export const ccMessages = {
  ccLabel: 'Cc',
  addCc: 'Add Cc address',
  removeCc: (address: string) => `Remove ${address}`,
  ccInvalid: 'Use a plain email address such as name@example.com.',
  ccTooMany: (limit: number) => `A reply can be copied to at most ${limit} addresses.`,
};
