interface Props {
    error: {
        status: number;
        message: string;
    };
}

export default function Error({ error }: Props) {
    return (
        <>
            <div className="flex min-h-screen items-center justify-center bg-panel px-6 text-slate-900">
                <main className="flex items-center gap-4 text-slate-600">
                    <span className="border-r border-slate-200 pr-4 text-lg font-medium text-slate-900">
                        {error.status}
                    </span>
                    <div className="space-y-3">
                        <h1 className="font-semibold">
                            {error.status === 404 ? 'Page unavailable' : 'Harbor could not open this page'}
                        </h1>
                        <p className="text-sm">{error.message}</p>
                        <a href="/dashboard" className="quick">
                            Return to dashboard
                        </a>
                    </div>
                </main>
            </div>
        </>
    );
}
