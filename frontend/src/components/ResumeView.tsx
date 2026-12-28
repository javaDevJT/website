import type { CSSProperties } from 'react';
import './ResumeView.css';

interface ResumeViewProps {
  text: string;
  accent: string;
  downloadUrl: string;
}

function ResumeBlock({ block }: { block: string }) {
  const [body, ...items] = block.split('\n- ');
  const [title, date, ...notes] = body.split('\n');
  const [role, ...employer] = title.split(' | ');
  const labelEnd = body.indexOf(': ');

  if (body.includes('@')) {
    return <p className="resume-contact">{body}</p>;
  }
  if (!date && (title.endsWith(':') || title.startsWith('Skills ('))) {
    return <h3>{title.replace(/:$/, '')}</h3>;
  }
  if (/^(Bachelor|Master|Doctor) of /.test(body)) {
    return <h4 className="resume-degree">{body}</h4>;
  }
  if (!date && labelEnd > 0 && labelEnd < 32 && items.length === 0) {
    return (
      <p className="resume-skill">
        <strong>{body.slice(0, labelEnd)}</strong>
        <span>{body.slice(labelEnd + 2)}</span>
      </p>
    );
  }

  return (
    <div className="resume-block">
      {employer.length > 0 && date ? (
        <>
          <div className="resume-role"><h4>{role}</h4><span>{date}</span></div>
          <p>{employer.join(' | ')}</p>
          {notes.map((note, i) => <p className="resume-note" key={i}>{note}</p>)}
        </>
      ) : <p>{body}</p>}
      {items.length > 0 && (
        <ul>{items.map((item, i) => <li key={i}>{item}</li>)}</ul>
      )}
    </div>
  );
}

export default function ResumeView({ text, accent, downloadUrl }: ResumeViewProps) {
  const [name, ...blocks] = text.split('\n\n');
  if (!blocks.length) return <span>{text}</span>;

  return (
    <article className="resume-view" aria-label="Résumé" style={{ '--resume-accent': accent } as CSSProperties}>
      <header>
        <h2>{name}</h2>
        <a href={downloadUrl} download>Download PDF</a>
      </header>
      {blocks.map((block, i) => <ResumeBlock key={i} block={block} />)}
    </article>
  );
}
