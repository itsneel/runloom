import { Pipe, PipeTransform } from '@angular/core';
import { Marked } from 'marked';

// Return ordinary HTML for Angular's innerHTML sanitizer. Do not load remote
// resources merely because a shared workflow was opened.
const markdown = new Marked({
  breaks: true,
  renderer: {
    html: () => '',
    image: () => '',
    link({ href, tokens }) {
      const label = this.parser.parseInline(tokens);
      if (!/^https?:\/\//i.test(href)) return label;
      const safe = href.replaceAll('&', '&amp;').replaceAll('"', '&quot;').replaceAll('<', '&lt;');
      return '<a target="_blank" rel="noopener noreferrer" href="' + safe + '">' + label + '</a>';
    },
  },
});

@Pipe({ name: 'noteMarkdown' })
export class NoteMarkdown implements PipeTransform {
  public transform(body = ''): string {
    return markdown.parse(body, { async: false });
  }
}
