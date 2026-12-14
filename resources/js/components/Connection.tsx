import type { Machine } from './Resources';
import { useDefaults } from '../useDefaults';
import { useForm, usePage } from '@inertiajs/react';
import { useState } from 'react';

export default function Connection({ close, server }: { close: () => void; server?: Machine }) {
    const { laboratory } = usePage<{ laboratory: boolean }>().props;
    const prefs = useDefaults();
    const [fresh, setFresh] = useState(false);
    const [zone, setZone] = useState('UTC');
    const form = useForm({
        name: server?.name ?? '',
        host: server?.host ?? '',
        username: server?.username ?? (laboratory ? '' : prefs.username),
        port: server ? (server.port ? String(server.port) : '') : laboratory ? '' : prefs.port,
        environment: server?.environment ?? (laboratory ? 'development' : 'production'),
        keyPath: server || laboratory ? '' : prefs.keyPath,
    });
    const [file, setFile] = useState(false);
    const [verified, setVerified] = useState('');
    const [saving, setSaving] = useState(false);
    const field = (key: keyof typeof form.data, label: string, placeholder: string, required = false) => (
        <label>
            {label}
            <input
                required={required}
                readOnly={!!server && (key === 'host' || key === 'port')}
                placeholder={placeholder}
                value={form.data[key]}
                type={key === 'port' ? 'number' : 'text'}
                min={1}
                max={65535}
                onChange={(e) => form.setData(key, e.target.value)}
            />
        </label>
    );
    function submit() {
        setSaving(Boolean(verified));
        form.transform((data) => ({
            ...data,
            fresh: !server && fresh,
            timezone: zone,
            port: Number(data.port),
            keyPath: file ? data.keyPath : '',
        }));
        form.submit(
            verified && server ? 'put' : 'post',
            verified ? (server ? '/servers/' + server.id : '/servers') : '/server-connection-tests',
            {
                preserveScroll: true,
                onSuccess: (page) => {
                    if (verified) {
                        form.reset();
                        setVerified('');
                        setFile(false);
                        close();
                    } else
                        setVerified(
                            typeof page.flash?.connection === 'string'
                                ? page.flash.connection
                                : 'SSH connection verified',
                        );
                },
                onError: () => setVerified(''),
            },
        );
    }
    return (
        <form
            onSubmit={(event) => {
                event.preventDefault();
                submit();
            }}
            onChange={() => {
                setVerified('');
                form.clearErrors();
            }}
        >
            <fieldset className="grid gap-4 p-6" disabled={form.processing}>
                {!server && (
                    <div className="space-y-1">
                        <strong>{verified ? '2 · Review and save' : '1 · Verify SSH access'}</strong>
                        <p className="text-sm text-slate-500">
                            {verified
                                ? fresh
                                    ? 'Next, review the server setup before installing software.'
                                    : 'Next, Harbor scans the server so you can import or create websites.'
                                : 'Verify the host fingerprint in OpenSSH first. Testing reads server details without installing software.'}
                        </p>
                    </div>
                )}
                {!server && (
                    <>
                        <label>
                            Setup
                            <select
                                value={fresh ? 'fresh' : 'existing'}
                                onChange={(e) => setFresh(e.target.value === 'fresh')}
                            >
                                <option value="existing">Connect an existing server</option>
                                <option value="fresh">Provision a fresh server</option>
                            </select>
                        </label>
                        {fresh && (
                            <label>
                                Timezone
                                <input value={zone} onChange={(e) => setZone(e.target.value)} />
                            </label>
                        )}
                    </>
                )}
                {server && (
                    <p>
                        Retest the same host and port. Select the authentication method again and re-enter any key path
                        before saving. Saving replaces the local credentials reference.
                    </p>
                )}
                {laboratory && (
                    <p>
                        Registered Ubuntu lab aliases only. Leave SSH user and port empty to use the isolated lab
                        identity.
                    </p>
                )}
                {field('name', 'Server name', laboratory ? 'Primary' : 'Production web', true)}
                {field('host', 'Host, IP or SSH alias', laboratory ? 'harbor-lab-primary' : 'web.example.com', true)}
                <div className="grid grid-cols-[2fr_1fr] gap-4">
                    {field('username', 'SSH user', laboratory ? 'Registered user' : 'SSH config or local user')}
                    {field('port', 'Port', 'Auto')}
                </div>
                <label>
                    Environment
                    <select value={form.data.environment} onChange={(e) => form.setData('environment', e.target.value)}>
                        <option value="production">Production</option>
                        <option value="staging">Staging</option>
                        <option value="development">Development</option>
                    </select>
                </label>
                {!laboratory && (
                    <label>
                        Authentication
                        <select value={file ? 'file' : 'agent'} onChange={(e) => setFile(e.target.value === 'file')}>
                            <option value="agent">SSH agent and config</option>
                            <option value="file">Private key file</option>
                        </select>
                    </label>
                )}
                {file && field('keyPath', 'Local key path', '~/.ssh/id_ed25519', true)}
                {form.hasErrors && (
                    <p role="alert" className="rounded-lg bg-red-50 p-3 text-sm text-red-800">
                        {Object.values(form.errors).join(' ')}
                    </p>
                )}
                {verified && (
                    <p role="status" className="rounded-lg bg-teal-50 p-3 text-sm text-teal-800">
                        {verified}
                    </p>
                )}
            </fieldset>
            <div className="flex justify-end gap-3 border-t border-slate-200 px-6 py-4">
                <button type="button" disabled={form.processing} onClick={close}>
                    Cancel
                </button>
                <button type="submit" className="primary" disabled={form.processing}>
                    {form.processing
                        ? saving
                            ? 'Saving…'
                            : 'Connecting…'
                        : verified
                          ? 'Save server'
                          : 'Test connection'}
                </button>
            </div>
        </form>
    );
}
