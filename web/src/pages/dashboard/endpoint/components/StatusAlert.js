/** Reusable status alert */
export default function StatusAlert({ status, className = "" }) {
  const renderMessage = (msg) => {
    const parts = msg.split(/(https?:\/\/[^\s]+)/g);
    return parts.map((part, i) =>
      /^https?:\/\//.test(part)
        ? <a key={i} href={part} target="_blank" rel="noreferrer" className="underline font-medium">{part}</a>
        : part
    );
  };

  return (
    <div className={`p-2 rounded text-sm ${className} ${status.type === "success" ? "bg-ic-success/10 text-ic-success" :
        status.type === "warning" ? "bg-ic-warning/10 text-ic-warning" :
        status.type === "info" ? "bg-ic-info/10 text-ic-info" :
          "bg-ic-danger/10 text-ic-danger"
      }`}>
      {renderMessage(status.message)}
    </div>
  );
}
