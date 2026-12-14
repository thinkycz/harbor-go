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
                    <p className="text-sm">{error.message}</p>
                </main>
            </div>
        </>
    );
}
