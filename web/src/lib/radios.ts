// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

// A group of role=radio answers the keyboard as the system's does: the
// arrows choose the one before or after, Space the one in focus, Return
// goes on with the step. Which one Tab reaches is the group's to say.
export const radios = (go?: () => void) => (group: HTMLElement) => {
	const key = (e: KeyboardEvent) => {
		const all = [...group.querySelectorAll<HTMLElement>('[role=radio]')];
		const at = all.indexOf(e.target as HTMLElement);
		if (at < 0) return;
		const step = { ArrowDown: 1, ArrowRight: 1, ArrowUp: -1, ArrowLeft: -1 }[e.key];
		if (step) {
			const next = all[(at + step + all.length) % all.length];
			next.click();
			next.focus();
		} else if (e.key === ' ') all[at].click();
		else if (e.key === 'Enter' && go) go();
		else return;
		e.preventDefault();
	};
	group.addEventListener('keydown', key);
	return () => group.removeEventListener('keydown', key);
};
