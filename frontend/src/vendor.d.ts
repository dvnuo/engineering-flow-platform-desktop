// Types for what a package ships without them.

declare module 'mammoth/mammoth.browser.js' {
  interface Result {
    value: string;
    messages: Array<{ type: string; message: string }>;
  }
  const mammoth: {
    convertToHtml(input: { arrayBuffer: ArrayBuffer }): Promise<Result>;
  };
  export default mammoth;
}
