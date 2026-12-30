import { useDefaults } from '../useDefaults';
import { useForm } from '@inertiajs/react';
import Shell from '../layouts/Shell';
import { Panel } from '../components/Resources';

export default function Settings() {
    const form = useForm({ ...useDefaults() });
    function field(key: keyof typeof form.data, label: string, placeholder = '') {
        return (
            <label>
                {label}
                <input
                    placeholder={placeholder}
                    value={form.data[key]}
                    onChange={(e) => form.setData(key, e.target.value)}
                />
            </label>
        );
    }
    return (
        <Shell title="Settings">
            <form
                className="max-w-3xl space-y-5"
                onSubmit={(e) => {
                    e.preventDefault();
                    form.post('/settings');
                }}
            >
                <Panel title="New SSH connections">
                    <div className="grid gap-4 p-5 sm:grid-cols-2">
                        {field('username', 'User', 'SSH config or local user')}
                        {field('port', 'Port', 'SSH config or 22')}
                        <div className="sm:col-span-2">
                            {field('keyPath', 'Fallback key path', '~/.ssh/id_ed25519')}
                        </div>
                        <p className="text-slate-500 sm:col-span-2">
                            Leave overrides blank to use SSH aliases. The file is used only when you choose private key
                            authentication.
                        </p>
                    </div>
                </Panel>
                <Panel title="New projects">
                    <div className="grid gap-4 p-5 sm:grid-cols-2">
                        {field('folder', 'Folder under /var/www/{user}/')}
                        {field('php', 'PHP version')}
                    </div>
                </Panel>
                <p>
                    Existing connections and projects keep their settings. Deployment and destructive action
                    confirmations are always required.
                </p>
                <p role="status">
                    {Object.values(form.errors).join(' ') || (form.recentlySuccessful ? 'Defaults saved.' : '')}
                </p>
                <button className="primary" disabled={form.processing}>
                    Save defaults
                </button>
            </form>
        </Shell>
    );
}
