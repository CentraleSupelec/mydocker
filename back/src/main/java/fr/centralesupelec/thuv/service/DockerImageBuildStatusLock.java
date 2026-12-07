package fr.centralesupelec.thuv.service;

/**
 * Serializes the writes of a build's status between the answers of the Go API
 * (DockerImageResponseStreamObserver) and a stop (DockerImageBuildStopService): an answer reads,
 * checks and saves the build while holding it, so a stop can never be overwritten by an answer
 * that read the build before the stop was saved.
 */
public final class DockerImageBuildStatusLock {
    public static final Object MONITOR = new Object();

    private DockerImageBuildStatusLock() {
    }
}
