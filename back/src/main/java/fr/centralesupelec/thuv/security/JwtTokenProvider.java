package fr.centralesupelec.thuv.security;

import com.auth0.jwt.JWT;
import com.auth0.jwt.JWTCreator;
import com.auth0.jwt.JWTVerifier;
import com.auth0.jwt.algorithms.Algorithm;
import com.auth0.jwt.exceptions.JWTVerificationException;
import com.auth0.jwt.exceptions.TokenExpiredException;
import com.auth0.jwt.interfaces.DecodedJWT;
import fr.centralesupelec.thuv.security.dtos.TokenOrigin;
import io.sentry.Sentry;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.beans.factory.annotation.Value;
import org.springframework.stereotype.Component;

import java.util.Date;

@Component
public class JwtTokenProvider {
    private static final Logger logger = LoggerFactory.getLogger(JwtTokenProvider.class);

    /** Names the course a magic-link session was opened for; absent from every other origin. */
    private static final String COURSE_UUID_CLAIM = "courseUuid";

    private final int jwtExpirationInMs;

    private final Algorithm algorithmHS256;
    private final JWTVerifier verifier;

    public JwtTokenProvider(
            @Value("${app.jwtSecret}") String secret,
            @Value("${app.jwtExpirationInMs}") int expirationInMs
    ) {
        jwtExpirationInMs = expirationInMs;
        algorithmHS256 = Algorithm.HMAC256(secret);
        verifier = JWT.require(algorithmHS256).build();
    }

    public String generateToken(String username, String email, TokenOrigin tokenOrigin) {
        return generateToken(username, email, tokenOrigin, null);
    }

    /**
     * As above, naming the course the session was opened for; {@code courseUuid} null leaves the
     * claim out.
     */
    public String generateToken(String username, String email, TokenOrigin tokenOrigin, String courseUuid) {
        logger.info("Signing JWT for " + username);
        return sign(username, email, tokenOrigin, courseUuid);
    }

    /**
     * Signs a fresh token, valid for a full lifetime from now, for a session the caller has already
     * authenticated. Called on every authenticated request, so it logs at debug only.
     */
    public String renewToken(String username, String email, TokenOrigin tokenOrigin) {
        return renewToken(username, email, tokenOrigin, null);
    }

    /**
     * As above, keeping the course the session was opened for; {@code courseUuid} null leaves the
     * claim out.
     */
    public String renewToken(String username, String email, TokenOrigin tokenOrigin, String courseUuid) {
        logger.debug("Renewing JWT for {}", username);
        return sign(username, email, tokenOrigin, courseUuid);
    }

    private String sign(String username, String email, TokenOrigin tokenOrigin, String courseUuid) {
        Date now = new Date();
        Date expiryDate = new Date(now.getTime() + jwtExpirationInMs);

        JWTCreator.Builder builder = JWT.create()
                .withIssuer("thuv")
                .withExpiresAt(expiryDate)
                .withIssuedAt(now)
                .withSubject(username)
                .withClaim("email", email)
                .withClaim("origin", tokenOrigin.toString());
        if (courseUuid != null) {
            builder.withClaim(COURSE_UUID_CLAIM, courseUuid);
        }
        return builder.sign(algorithmHS256);
    }

    /**
     * Reads back the origin claim written by {@link #generateToken}. Returns null when the claim is
     * absent; callers must treat that as untrusted.
     */
    public String getOriginFromJWT(String token) {
        return JWT.decode(token).getClaim("origin").asString();
    }

    /** Reads back the course claim of a magic-link session. Returns null when the claim is absent. */
    public String getCourseUuidFromJWT(String token) {
        return JWT.decode(token).getClaim(COURSE_UUID_CLAIM).asString();
    }

    public String getEmailFromJWT(String token) {
        return JWT.decode(token).getClaim("email").asString();
    }

    /** The iat claim, in whole seconds as the JWT carries it; null when the claim is absent. */
    public Date getIssuedAtFromJWT(String token) {
        return JWT.decode(token).getIssuedAt();
    }

    public String getUsernameFromJWT(String token) {
        DecodedJWT jwt = JWT.decode(token);
        return jwt.getSubject();
    }

    public boolean validateToken(String token) {
        try {
            verifier.verify(token);
            return true;
        } catch (JWTVerificationException ex) {
            if (!(ex instanceof TokenExpiredException)) {
                Sentry.captureException(ex);
            }
            logger.warn("Invalid JWT signature: " + ex);
            return false;
        }
    }
}
