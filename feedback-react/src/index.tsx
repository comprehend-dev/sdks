import React, {useEffect, useRef, useState} from "react";
import {FeedbackKind, FeedbackName} from "@comprehend/feedback/lib/ComprehendFeedback";
import {comprehendFeedback} from "@comprehend/feedback";

/**
 * Shows a mini form for submitting instant feedback.
 * @param organization The comprehend organization name
 * @param target The target element path
 * @param cookie A unique identifier for routing replies to the user giving the feedback
 * @param caption An optional caption for the submit button (defaults to ✉)
 */
export function GatherFeeedbackMessageForm({organization, target, cookie, caption = "✉"} : {organization: string, target: FeedbackName, cookie: string, caption?: string}) {
    const feedback = comprehendFeedback(organization);

    const [isOpen, setIsOpen] = useState(false);
    const [position, setPosition] = useState<{ top: number; left: number }>({ top: 0, left: 0 });
    const [inputValue, setInputValue] = useState('');
    const [error, setError] = useState<string|undefined>(undefined);
    const buttonRef = useRef<HTMLButtonElement | null>(null);

    const togglePopup = () => {
        if (buttonRef.current) {
            const rect = buttonRef.current.getBoundingClientRect();
            setPosition({ top: rect.bottom + window.scrollY, left: rect.left + window.scrollX });
        }
        setIsOpen(!isOpen);
    };

    const handleSubmit = (e: React.FormEvent) => {
        e.preventDefault();
        feedback.send(target, FeedbackKind.message, inputValue, cookie).then((r) => {
            if (r.ok) {
                setIsOpen(false);
                setInputValue('');
            }
            else {
                if (r.status == 400)
                    r.json().then((j) => setError(j.error));
                else
                    setError(r.statusText);
            }
        });
    };

    // Close popup if clicked outside
    useEffect(() => {
        function handleClickOutside(event: MouseEvent) {
            if (
                buttonRef.current &&
                !buttonRef.current.contains(event.target as Node) &&
                !(event.target as HTMLElement).closest('#popup-form')
            ) {
                setIsOpen(false);
            }
        }
        if (isOpen) {
            document.addEventListener('mousedown', handleClickOutside);
        } else {
            document.removeEventListener('mousedown', handleClickOutside);
        }
        return () => {
            document.removeEventListener('mousedown', handleClickOutside);
        };
    }, [isOpen]);

    return (<>
        <button ref={buttonRef} onClick={togglePopup}>
            Open Form
        </button>
        {isOpen && (
            <div
                id="popup-form"
                style={{
                    position: 'absolute',
                    top: position.top,
                    left: position.left,
                    border: '1px solid #ccc',
                    backgroundColor: 'white',
                    padding: 12,
                    boxShadow: '0 2px 8px rgba(0,0,0,0.15)',
                    zIndex: 1000,
                }}
            >
                <form onSubmit={handleSubmit}>
                    {error !== undefined && <p>Error: {error}</p>}
                    <input
                        type="text"
                        value={inputValue}
                        onChange={(e) => setInputValue(e.target.value)}
                        autoFocus
                        placeholder="Your feedback..."
                    />
                    <button type="submit" style={{ marginLeft: 8 }}>
                        Submit
                    </button>
                </form>
            </div>
        )}
    </>);
}
